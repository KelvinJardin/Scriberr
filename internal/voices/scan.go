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
			WHERE v.transcription_job_id = latest.id AND v.execution_id = latest.execution_id
				AND (v.done OR v.attempts >= ?))
		ORDER BY latest.created_at DESC`,
		models.StatusCompleted, models.StatusCompleted, maxAttempts).Scan(&jobs).Error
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
	quotes := map[string]map[string]string{}
	for _, job := range waiting {
		if len(batch) == scanBatch {
			break
		}
		var scan models.VoiceScan
		if err := s.db.WithContext(ctx).Limit(1).Find(&scan, "transcription_job_id = ?", job.ID).Error; err != nil {
			return false, err
		}
		if scan.ExecutionID == job.ExecutionID && scan.Attempts > 0 {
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
		turns, said := speakerTurns(record.Transcript)
		quotes[job.ID] = said
		batch = append(batch, job)
		requests = append(requests, adapters.VoiceRequest{Audio: record.AudioPath, Speakers: turns})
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
				TranscriptionJobID: job.ID, ExecutionID: job.ExecutionID, Attempts: job.Attempts + 1, Error: err.Error(),
			}).Error; saveErr != nil {
				return false, saveErr
			}
		}
		return true, err
	}
	for i, job := range batch {
		if err := s.saveScan(ctx, job, results[i], quotes[job.ID]); err != nil {
			return true, err
		}
		logger.Info("Voices read", "job_id", job.ID, "voices", len(results[i].Speakers), "error", results[i].Error)
	}
	return true, nil
}

// saveScan stores the voices of one recording and names the ones that are known.
func (s *Service) saveScan(ctx context.Context, job scanJob, result adapters.VoiceResult, quotes map[string]string) error {
	return s.change(ctx, func(tx *gorm.DB) error {
		var exists int64
		if err := tx.Model(&models.TranscriptionJob{}).Where("id = ?", job.ID).Count(&exists).Error; err != nil {
			return err
		}
		if exists == 0 {
			return nil // deleted while its voices were being read
		}
		var earlier int64
		if err := tx.Model(&models.VoiceScan{}).
			Where("transcription_job_id = ? AND execution_id <> ?", job.ID, job.ExecutionID).Count(&earlier).Error; err != nil {
			return err
		}
		if err := tx.Save(&models.VoiceScan{
			TranscriptionJobID: job.ID, ExecutionID: job.ExecutionID, Done: true, Attempts: job.Attempts + 1, Error: result.Error,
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
		if len(old) > 0 {
			// Transcribed again: the same labels can now mean other people. Drop the
			// names that came with a voice and give them back by voice below.
			for i := range old {
				if err := tx.Where("transcription_job_id = ? AND original_speaker = ?", job.ID, old[i].Speaker).
					Delete(&models.SpeakerMapping{}).Error; err != nil {
					return err
				}
			}
			if err := tx.Where("transcription_job_id = ?", job.ID).Delete(&models.VoiceSample{}).Error; err != nil {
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

		for label, print := range result.Speakers {
			sample := models.VoiceSample{
				TranscriptionJobID: job.ID, Speaker: label, Embedding: print.Embedding, Seconds: print.Seconds,
				ClipStart: print.ClipStart, ClipEnd: print.ClipEnd, Quote: quotes[label], Status: models.VoicePending,
			}
			if match := sameVoice(old, print.Embedding); match != nil {
				sample.Status, sample.NotPeople = match.Status, match.NotPeople
				if match.PersonID != nil {
					var person models.Person
					if err := first(tx, &person, *match.PersonID); err != nil {
						return err
					}
					if err := assign(tx, &sample, &person, match.Status); err != nil {
						return err
					}
					continue
				}
			} else if earlier == 0 && isRealName(names[label], label) {
				// The user named this speaker before voices were learned.
				person, err := findOrCreatePerson(tx, names[label])
				if err != nil {
					return err
				}
				if err := assign(tx, &sample, person, models.VoiceConfirmed); err != nil {
					return err
				}
				continue
			}
			if err := tx.Create(&sample).Error; err != nil {
				return err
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

// speakerTurns returns when each speaker talks, and what they say in their longest turn.
func speakerTurns(transcript *string) (turns map[string][][2]float64, quotes map[string]string) {
	turns, quotes = map[string][][2]float64{}, map[string]string{}
	if transcript == nil {
		return turns, quotes
	}
	var parsed struct {
		Segments []struct {
			Start   float64 `json:"start"`
			End     float64 `json:"end"`
			Text    string  `json:"text"`
			Speaker string  `json:"speaker"`
		} `json:"segments"`
	}
	if err := json.Unmarshal([]byte(*transcript), &parsed); err != nil {
		return turns, quotes
	}
	longest := map[string]float64{}
	for _, seg := range parsed.Segments {
		if seg.Speaker == "" || seg.End <= seg.Start {
			continue
		}
		turns[seg.Speaker] = append(turns[seg.Speaker], [2]float64{seg.Start, seg.End})
		if length := seg.End - seg.Start; length > longest[seg.Speaker] {
			longest[seg.Speaker] = length
			text := []rune(strings.TrimSpace(seg.Text))
			if len(text) > maxQuote {
				text = append(text[:maxQuote], '…')
			}
			quotes[seg.Speaker] = string(text)
		}
	}
	return turns, quotes
}
