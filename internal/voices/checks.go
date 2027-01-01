package voices

import (
	"cmp"
	"context"
	"slices"
	"time"

	"scriberr/internal/models"
)

const maxOptions = 4

// Check is one question for the user: who is this?
type Check struct {
	Voice   uint      `json:"voice"`  // the answer names this whole voice; 0 when it is about one clip
	Clips   []uint    `json:"clips"`  // what to play, the best example first
	Person  string    `json:"person"` // the name it has now
	Quote   string    `json:"quote"`
	JobID   string    `json:"job_id"`
	Title   string    `json:"title"`
	Date    time.Time `json:"date"`
	Options []string  `json:"options"` // who it can be, the most likely first
	Unknown bool      `json:"unknown"` // "I don't know" is a possible answer
}

// Checks lists everything Scriberr is not sure of, for all people. Questions about a
// whole voice come first, because one answer settles many clips.
// With a job ID it only asks about that recording, also about voices with little speech.
func (s *Service) Checks(ctx context.Context, jobID string) ([]Check, error) {
	st, err := s.load(ctx)
	if err != nil {
		return nil, err
	}
	overview, err := s.overview(ctx, st)
	if err != nil {
		return nil, err
	}
	samples := map[uint]*models.VoiceSample{}
	for i := range st.samples {
		samples[st.samples[i].ID] = &st.samples[i]
	}

	checks, asked := []Check{}, map[uint]bool{}
	askVoice := func(v *models.VoiceSample) {
		clips, quote := show(st.clips[v.ID], v)
		if len(clips) > 0 && !asked[v.ID] && (jobID == "" || v.TranscriptionJobID == jobID) {
			asked[v.ID] = true
			checks = append(checks, st.question(v, v.ID, clips, quote, v.Embedding))
		}
	}
	if jobID != "" {
		// Voices that hold back the recording come first.
		for _, must := range []bool{true, false} {
			for i := range st.samples {
				v := &st.samples[i]
				if v.TranscriptionJobID != jobID || v.Status == models.VoiceIgnored || v.Seconds < minAskSeconds {
					continue
				}
				if voice := st.speaker(v); voice.Certainty != Known && voice.Ask == must {
					askVoice(v)
				}
			}
		}
	}
	for _, voice := range overview.Unnamed {
		askVoice(samples[voice.IDs[0]])
	}
	for _, doubt := range overview.Doubts {
		askVoice(samples[doubt.ID])
	}
	for i := range st.samples {
		v := &st.samples[i]
		if _, exists := st.jobs[v.TranscriptionJobID]; exists && v.PersonID != nil && v.Status == models.VoiceAuto {
			if print := st.prints[*v.PersonID]; print == nil || percent(similarity(v.Embedding, print)) < AutoPercent {
				askVoice(v)
			}
		}
	}
	for i := range st.samples {
		v := &st.samples[i]
		if _, exists := st.jobs[v.TranscriptionJobID]; !exists || v.PersonID == nil || asked[v.ID] || (jobID != "" && v.TranscriptionJobID != jobID) {
			continue
		}
		for _, c := range st.clips[v.ID] {
			if c.Verdict != models.ClipUnheard {
				continue
			}
			if _, odd := st.otherPerson(&c, v.Embedding, *v.PersonID); odd {
				checks = append(checks, st.question(v, 0, []uint{c.ID}, c.Quote, c.Embedding))
			}
		}
	}
	return checks, nil
}

func (st *state) question(v *models.VoiceSample, voice uint, clips []uint, quote string, embedding []float32) Check {
	job := st.jobs[v.TranscriptionJobID]
	check := Check{Voice: voice, Clips: clips, Quote: quote, JobID: job.ID, Title: job.Title, Date: job.CreatedAt, Options: []string{}}
	check.Unknown = voice != 0 && v.Status != models.VoiceConfirmed
	var ids []uint
	for id := range st.prints {
		if !slices.Contains(v.NotPeople, id) {
			ids = append(ids, id)
		}
	}
	slices.SortFunc(ids, func(a, b uint) int {
		return cmp.Or(cmp.Compare(similarity(embedding, st.prints[b]), similarity(embedding, st.prints[a])), cmp.Compare(a, b))
	})
	ids = ids[:min(len(ids), maxOptions)]
	if v.PersonID != nil {
		check.Person = st.names[*v.PersonID]
		if !slices.Contains(ids, *v.PersonID) { // the name it has now is always a choice
			ids = append(ids[:min(len(ids), maxOptions-1)], *v.PersonID)
		}
	}
	for _, id := range ids {
		check.Options = append(check.Options, st.names[id])
	}
	return check
}
