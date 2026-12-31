package voices

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"scriberr/internal/models"
	"scriberr/internal/transcription/adapters"
	"scriberr/pkg/logger"

	"gorm.io/gorm"
)

const (
	scanInterval = 20 * time.Second
	scanBatch    = 5 // recordings per model load
	scanTimeout  = 30 * time.Minute
	maxAttempts  = 6
	maxQuote     = 160
	scanVersion  = 2 // raise this to read the voices of every recording again
)

// Run reads the voices of every finished recording, old and new, until ctx ends.
// It works apart from the transcription queue so that it cannot delay or fail a job.
func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(scanInterval)
	defer ticker.Stop()
	for {
		for {
			more, err := s.ScanNext(ctx)
			if err != nil && ctx.Err() == nil {
				logger.Error("Reading voices failed", "error", err)
			}
			if !more || err != nil {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

type scanJob struct {
	ID          string
	ExecutionID string // changes when the recording is transcribed again
	Attempts    int
}

// waiting lists finished recordings with speakers whose voices are not read yet.
func (s *Service) waiting(ctx context.Context) ([]scanJob, error) {
	var jobs []scanJob
	err := s.db.WithContext(ctx).Raw(`
		SELECT * FROM (
			SELECT j.id, j.created_at, COALESCE((
				SELECT e.id FROM transcription_job_executions e
				WHERE e.transcription_job_id = j.id AND e.status = ?
				ORDER BY e.started_at DESC LIMIT 1), '') AS execution_id
			FROM transcription_jobs j
			WHERE j.status = ? AND j.deleted_at IS NULL AND NOT j.is_multi_track
				AND j.transcript LIKE '%"speaker"%'
		) latest
		WHERE NOT EXISTS (
			SELECT 1 FROM voice_scans v
			WHERE v.transcription_job_id = latest.id AND v.execution_id = latest.execution_id AND v.version = ?
				AND (v.done OR v.attempts >= ?))
		ORDER BY latest.created_at DESC`,
		models.StatusCompleted, models.StatusCompleted, scanVersion, maxAttempts).Scan(&jobs).Error
	return jobs, err
}

// ScanNext reads the voices of the next few recordings. It reports whether it did any.
func (s *Service) ScanNext(ctx context.Context) (bool, error) {
	waiting, err := s.waiting(ctx)
	if err != nil || len(waiting) == 0 {
		return false, err
	}

	var batch []scanJob
	var requests []adapters.VoiceRequest
	said := map[string]*transcript{}
	for _, job := range waiting {
		if len(batch) == scanBatch {
			break
		}
		var scan models.VoiceScan
		if err := s.db.WithContext(ctx).Limit(1).Find(&scan, "transcription_job_id = ?", job.ID).Error; err != nil {
			return false, err
		}
		if scan.ExecutionID == job.ExecutionID && scan.Version == scanVersion && scan.Attempts > 0 {
			job.Attempts = scan.Attempts
			// Wait longer after each failure: 5 minutes, 20 minutes, 45 minutes...
			if time.Since(scan.UpdatedAt) < time.Duration(job.Attempts*job.Attempts)*5*time.Minute {
				continue
			}
		}
		var record models.TranscriptionJob
		if err := s.db.WithContext(ctx).Select("id, audio_path, transcript").First(&record, "id = ?", job.ID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				continue // deleted a moment ago
			}
			return false, err
		}
		said[job.ID] = parseTranscript(record.Transcript)
		batch = append(batch, job)
		requests = append(requests, adapters.VoiceRequest{Audio: record.AudioPath, Speakers: said[job.ID].turns()})
	}
	if len(batch) == 0 {
		return false, nil
	}

	scanCtx, cancel := context.WithTimeout(ctx, scanTimeout)
	defer cancel()
	results, err := s.embedder.Embed(scanCtx, requests)
	if err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err() // shutting down is not a failure of the recording
		}
		for _, job := range batch {
			if saveErr := s.db.WithContext(ctx).Save(&models.VoiceScan{
				TranscriptionJobID: job.ID, ExecutionID: job.ExecutionID, Version: scanVersion,
				Attempts: job.Attempts + 1, Error: err.Error(),
			}).Error; saveErr != nil {
				return false, saveErr
			}
		}
		return true, err
	}
	for i, job := range batch {
		if err := s.saveScan(ctx, job, results[i], said[job.ID]); err != nil {
			return true, err
		}
		logger.Info("Voices read", "job_id", job.ID, "voices", len(results[i].Speakers), "error", results[i].Error)
	}
	return true, nil
}

// saveScan stores the voices of one recording and names the ones that are known.
func (s *Service) saveScan(ctx context.Context, job scanJob, result adapters.VoiceResult, said *transcript) error {
	return s.change(ctx, func(tx *gorm.DB) error {
		var exists int64
		if err := tx.Model(&models.TranscriptionJob{}).Where("id = ?", job.ID).Count(&exists).Error; err != nil {
			return err
		}
		if exists == 0 {
			return nil // deleted while its voices were being read
		}
		var before models.VoiceScan
		if err := tx.Limit(1).Find(&before, "transcription_job_id = ?", job.ID).Error; err != nil {
			return err
		}
		if err := tx.Save(&models.VoiceScan{
			TranscriptionJobID: job.ID, ExecutionID: job.ExecutionID, Version: scanVersion, Done: true,
			Attempts: job.Attempts + 1, Error: result.Error,
		}).Error; err != nil {
			return err
		}
		if len(result.Speakers) == 0 {
			return nil
		}

		var old []models.VoiceSample
		if err := tx.Where("transcription_job_id = ?", job.ID).Find(&old).Error; err != nil {
			return err
		}
		var answered []models.VoiceClip // what the user said about clips of this recording
		if err := tx.Where("verdict <> '' AND sample_id IN (?)",
			tx.Model(&models.VoiceSample{}).Select("id").Where("transcription_job_id = ?", job.ID)).Find(&answered).Error; err != nil {
			return err
		}
		sameLabels := before.TranscriptionJobID != "" && before.ExecutionID == job.ExecutionID
		if len(old) > 0 && !sameLabels {
			// Transcribed again: the same labels can now mean other people. Drop the
			// names that came with a voice and give them back by voice below.
			for i := range old {
				if err := tx.Where("transcription_job_id = ? AND original_speaker = ?", job.ID, old[i].Speaker).
					Delete(&models.SpeakerMapping{}).Error; err != nil {
					return err
				}
			}
			if err := deleteVoices(tx, "transcription_job_id = ?", job.ID); err != nil {
				return err
			}
		}
		var mappings []models.SpeakerMapping
		if err := tx.Where("transcription_job_id = ?", job.ID).Find(&mappings).Error; err != nil {
			return err
		}
		names := map[string]string{}
		for _, m := range mappings {
			names[m.OriginalSpeaker] = m.CustomName
		}

		for label, prints := range result.Speakers {
			if len(prints) == 0 {
				continue
			}
			clips := make([]models.VoiceClip, len(prints))
			for i, p := range prints {
				clips[i] = models.VoiceClip{Start: p.Start, End: p.End, Embedding: p.Embedding, Quote: said.quote(p.Start, p.End)}
				for _, a := range answered {
					if min(a.End, p.End)-max(a.Start, p.Start) >= (p.End-p.Start)/2 {
						clips[i].Verdict, clips[i].PersonID = a.Verdict, a.PersonID
					}
				}
			}
			sample := models.VoiceSample{TranscriptionJobID: job.ID, Speaker: label, Status: models.VoicePending}
			sample.Embedding, sample.Seconds = voicePrint(clips)

			var personID *uint
			known := false
			if sameLabels {
				for i := range old {
					if old[i].Speaker == label {
						known = true
						old[i].Embedding, old[i].Seconds = sample.Embedding, sample.Seconds
						sample = old[i]
						if err := tx.Where("sample_id = ?", sample.ID).Delete(&models.VoiceClip{}).Error; err != nil {
							return err
						}
					}
				}
			} else if match := sameVoice(old, sample.Embedding); match != nil {
				known = true
				sample.Status, sample.NotPeople, sample.Settled = match.Status, match.NotPeople, match.Settled
				personID = match.PersonID
			}
			if err := tx.Save(&sample).Error; err != nil {
				return err
			}
			for i := range clips {
				clips[i].SampleID = sample.ID
			}
			if err := tx.Create(&clips).Error; err != nil {
				return err
			}

			switch {
			case personID != nil:
				var person models.Person
				if err := first(tx, &person, *personID); err != nil {
					return err
				}
				if err := assign(tx, &sample, &person, sample.Status); err != nil {
					return err
				}
			case !known && before.TranscriptionJobID == "" && isRealName(names[label], label):
				// The user named this speaker before voices were learned.
				person, err := findOrCreatePerson(tx, names[label])
				if err != nil {
					return err
				}
				if err := assign(tx, &sample, person, models.VoiceConfirmed); err != nil {
					return err
				}
			default:
				if _, err := refresh(tx, &sample); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// sameVoice finds the voice from the previous transcription of the same recording.
func sameVoice(old []models.VoiceSample, embedding []float32) *models.VoiceSample {
	var match *models.VoiceSample
	best := 0.0
	for i := range old {
		if score := similarity(old[i].Embedding, embedding); score > best && percent(score) >= AutoPercent {
			best, match = score, &old[i]
		}
	}
	return match
}

type transcript struct {
	Segments []struct {
		Start   float64 `json:"start"`
		End     float64 `json:"end"`
		Text    string  `json:"text"`
		Speaker string  `json:"speaker"`
	} `json:"segments"`
	Words []struct {
		Start float64 `json:"start"`
		End   float64 `json:"end"`
		Word  string  `json:"word"`
	} `json:"word_segments"`
}

func parseTranscript(text *string) *transcript {
	t := &transcript{}
	if text != nil {
		if err := json.Unmarshal([]byte(*text), t); err != nil {
			return &transcript{}
		}
	}
	return t
}

// turns returns when each speaker talks.
func (t *transcript) turns() map[string][][2]float64 {
	turns := map[string][][2]float64{}
	for _, seg := range t.Segments {
		if seg.Speaker != "" && seg.End > seg.Start {
			turns[seg.Speaker] = append(turns[seg.Speaker], [2]float64{seg.Start, seg.End})
		}
	}
	return turns
}

// quote returns what is said between two moments.
func (t *transcript) quote(start, end float64) string {
	inside := func(from, to float64) bool { return (from+to)/2 >= start && (from+to)/2 <= end }
	var said []string
	for _, w := range t.Words {
		if inside(w.Start, w.End) {
			said = append(said, w.Word)
		}
	}
	if len(t.Words) == 0 { // no word times: use the whole sentences
		for _, seg := range t.Segments {
			if min(seg.End, end) > max(seg.Start, start) {
				said = append(said, seg.Text)
			}
		}
	}
	text := []rune(strings.Join(strings.Fields(strings.Join(said, " ")), " "))
	if len(text) > maxQuote {
		text = append(text[:maxQuote], '…')
	}
	return string(text)
}
