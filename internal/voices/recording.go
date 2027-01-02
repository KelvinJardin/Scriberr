package voices

import (
	"context"
	"errors"
	"slices"
	"time"

	"scriberr/internal/final"
	"scriberr/internal/models"

	"gorm.io/gorm"
)

// Certainty is how sure Scriberr is of the name of a voice.
type Certainty string

const (
	Known   Certainty = "known"   // the user named it, or it matches at AutoPercent or more
	Unsure  Certainty = "unsure"  // Name is only the most likely person
	Unknown Certainty = "unknown" // sounds like nobody, or the user does not know who it is
)

// RecordingVoice is one speaker of a recording.
type RecordingVoice struct {
	ID        uint      `json:"id"` // 0: named by hand, without a voiceprint
	Speaker   string    `json:"speaker"`
	PersonID  uint      `json:"person_id"`
	Name      string    `json:"name"`
	Named     bool      `json:"named"` // false: Name is only a suggestion
	Certainty Certainty `json:"certainty"`
	Confirmed bool      `json:"confirmed"`
	Match     int       `json:"match"`
	Seconds   float64   `json:"seconds"`
	Ask       bool      `json:"ask"` // only the user can settle this one
	Clips     []uint    `json:"clips"`
	Unheard   int       `json:"unheard"` // clips the user did not answer yet
}

// MovedClip is a part of a voice that the user gave to someone else.
type MovedClip struct {
	Speaker string  `json:"speaker"`
	Start   float64 `json:"start"`
	End     float64 `json:"end"`
	Name    string  `json:"name"`
}

// CorrectedWord is a word that was heard wrong.
type CorrectedWord struct {
	Start      float64 `json:"start"`
	Heard      string  `json:"heard"`
	Answer     string  `json:"answer"`
	Everywhere bool    `json:"everywhere"` // wrong in every place, not only here
}

// Recording is who speaks in one recording.
type Recording struct {
	JobID      string           `json:"job_id"`
	Title      string           `json:"title"`
	Date       time.Time        `json:"date"`        // when Scriberr got it
	RecordedAt *time.Time       `json:"recorded_at"` // when it was made, if known
	Device     string           `json:"device"`
	Setting    string           `json:"setting"`
	Read       bool             `json:"read"`       // false: its voices are still being read
	WordsRead  bool             `json:"words_read"` // false: its words are still being looked at
	Ask        int              `json:"to_check"`   // voices that need the user
	Me         string           `json:"me"`         // the name of the user, if known
	Voices     []RecordingVoice `json:"voices"`
	Moved      []MovedClip      `json:"moved"`
	Words      []CorrectedWord  `json:"words"`
}

// Moves returns the parts of a recording that the user gave to someone else.
func (s *Service) Moves(ctx context.Context, jobID string) ([]final.Move, error) {
	r, err := s.Recording(ctx, jobID)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	moves := make([]final.Move, len(r.Moved))
	for i, m := range r.Moved {
		moves[i] = final.Move{Speaker: m.Speaker, Start: m.Start, End: m.End, Name: m.Name}
		for _, v := range r.Voices {
			if v.Certainty == Known && v.Name == m.Name {
				moves[i].Label = v.Speaker
				break
			}
		}
	}
	return moves, nil
}

// Recordings tells for every finished recording who speaks in it.
func (s *Service) Recordings(ctx context.Context) ([]Recording, error) {
	st, err := s.load(ctx)
	if err != nil {
		return nil, err
	}
	return s.recordings(ctx, st, "")
}

// Recording tells who speaks in one recording.
func (s *Service) Recording(ctx context.Context, jobID string) (*Recording, error) {
	st, err := s.load(ctx)
	if err != nil {
		return nil, err
	}
	found, err := s.recordings(ctx, st, jobID)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, ErrNotFound
	}
	return &found[0], nil
}

// recordings lists one recording, or all of them when only is empty.
func (s *Service) recordings(ctx context.Context, st *state, only string) ([]Recording, error) {
	waiting, err := s.waiting(ctx)
	if err != nil {
		return nil, err
	}
	unread := map[string]bool{}
	for _, job := range waiting {
		unread[job.ID] = true
	}
	query := s.db.WithContext(ctx).Model(&models.TranscriptionJob{}).Where("status = ?", models.StatusCompleted).Order("created_at DESC")
	mapped := s.db.WithContext(ctx).Order("original_speaker")
	if only != "" {
		query, mapped = query.Where("id = ?", only), mapped.Where("transcription_job_id = ?", only)
	}
	words := s.db.WithContext(ctx).Where("status IN ?", []models.WordStatus{models.WordFixed, models.WordAuto}).Order("start")
	if only != "" {
		words = words.Where("transcription_job_id = ?", only)
	}
	var corrected []models.WordCheck
	if err := words.Find(&corrected).Error; err != nil {
		return nil, err
	}
	var looked []string
	if err := s.db.WithContext(ctx).Raw(`
		SELECT w.transcription_job_id FROM word_scans w WHERE w.done AND w.execution_id = COALESCE((
			SELECT e.id FROM transcription_job_executions e
			WHERE e.transcription_job_id = w.transcription_job_id AND e.status = ?
			ORDER BY e.started_at DESC LIMIT 1), '')`, models.StatusCompleted).Scan(&looked).Error; err != nil {
		return nil, err
	}
	var ids []string
	if err := query.Pluck("id", &ids).Error; err != nil {
		return nil, err
	}
	var mappings []models.SpeakerMapping
	if err := mapped.Find(&mappings).Error; err != nil {
		return nil, err
	}

	me := ""
	for _, p := range st.people {
		if p.IsMe {
			me = p.Name
		}
	}
	list, at := make([]Recording, len(ids)), map[string]*Recording{}
	for i, id := range ids {
		job := st.jobs[id]
		list[i] = Recording{
			JobID: id, Title: job.Title, Date: job.CreatedAt, RecordedAt: job.RecordedAt,
			Device: job.Device, Setting: job.Setting, Read: !unread[id], Me: me,
			Voices: []RecordingVoice{}, Moved: []MovedClip{}, Words: []CorrectedWord{},
		}
		at[id] = &list[i]
	}
	seen := map[[2]string]bool{}
	for i := range st.samples {
		v := &st.samples[i]
		r := at[v.TranscriptionJobID]
		if r == nil {
			continue
		}
		seen[[2]string{v.TranscriptionJobID, v.Speaker}] = true
		voice := st.speaker(v)
		if voice.Ask {
			r.Ask++
		}
		r.Voices = append(r.Voices, voice)
		for _, c := range st.clips[v.ID] {
			if c.Verdict == models.ClipYes && (v.PersonID == nil || *c.PersonID != *v.PersonID) {
				r.Moved = append(r.Moved, MovedClip{Speaker: v.Speaker, Start: c.Start, End: c.End, Name: st.names[*c.PersonID]})
			}
		}
	}
	for _, m := range mappings {
		if r := at[m.TranscriptionJobID]; r != nil && !seen[[2]string{m.TranscriptionJobID, m.OriginalSpeaker}] && isRealName(m.CustomName, m.OriginalSpeaker) {
			r.Voices = append(r.Voices, RecordingVoice{
				Speaker: m.OriginalSpeaker, Name: m.CustomName, Certainty: Known, Confirmed: true, Clips: []uint{},
			})
		}
	}
	for _, id := range looked {
		if r := at[id]; r != nil {
			r.WordsRead = true
		}
	}
	for _, c := range corrected {
		if r := at[c.TranscriptionJobID]; r != nil {
			r.Words = append(r.Words, CorrectedWord{Start: c.Start, Heard: c.Heard, Answer: c.Answer, Everywhere: c.Unknown})
		}
	}
	for i := range list {
		slices.SortStableFunc(list[i].Voices, func(a, b RecordingVoice) int {
			switch {
			case a.Speaker < b.Speaker:
				return -1
			case a.Speaker > b.Speaker:
				return 1
			}
			return 0
		})
	}
	return list, nil
}

// speaker tells who a voice is and whether the user has to look at it.
func (st *state) speaker(v *models.VoiceSample) RecordingVoice {
	voice := RecordingVoice{ID: v.ID, Speaker: v.Speaker, Certainty: Unknown, Seconds: v.Seconds, Named: v.PersonID != nil}
	voice.Clips, _ = show(st.clips[v.ID], v)
	for _, c := range st.clips[v.ID] {
		if c.Verdict == models.ClipUnheard {
			voice.Unheard++
		}
	}
	// A voice with little speech cannot reach AutoPercent: asking about it every time helps nobody.
	long := v.Seconds >= minAutoSeconds && len(voice.Clips) > 0
	switch {
	case v.PersonID != nil && v.Status == models.VoiceConfirmed:
		voice.PersonID, voice.Certainty, voice.Confirmed = *v.PersonID, Known, true
	case v.PersonID != nil:
		voice.PersonID, voice.Certainty = *v.PersonID, Known
		if print := st.prints[*v.PersonID]; print != nil {
			voice.Match = percent(similarity(v.Embedding, print))
		}
		if voice.Match < AutoPercent {
			voice.Certainty, voice.Ask = Unsure, long
		}
	case v.Status == models.VoicePending:
		voice.Ask = long
		if id, match := bestPerson(v, st.prints); match >= SuggestPercent {
			voice.PersonID, voice.Match, voice.Certainty = id, match, Unsure
		}
	}
	voice.Name = st.names[voice.PersonID]
	return voice
}

// SetMe says which person the user is. Only one person can be the user.
func (s *Service) SetMe(ctx context.Context, personID uint, me bool) error {
	return s.change(ctx, func(tx *gorm.DB) error {
		var person models.Person
		if err := first(tx, &person, personID); err != nil {
			return err
		}
		if me {
			if err := tx.Model(&models.Person{}).Where("is_me").Update("is_me", false).Error; err != nil {
				return err
			}
		}
		return tx.Model(&person).Update("is_me", me).Error
	})
}
