// Package voices learns how people sound and names the speakers of new recordings.
package voices

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"

	"scriberr/internal/models"
	"scriberr/internal/transcription/adapters"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrNotFound means the voice or person does not exist (any more).
var ErrNotFound = errors.New("voice or person not found")

// ErrBadName means the name is empty, too long, or a speaker label.
var ErrBadName = errors.New("enter a name of 1 to 100 characters")

// Embedder makes voiceprints.
type Embedder interface {
	Embed(ctx context.Context, requests []adapters.VoiceRequest) ([]adapters.VoiceResult, error)
}

// Service keeps the known people and the voices found in recordings.
type Service struct {
	db       *gorm.DB
	embedder Embedder
	mu       sync.Mutex // one change at a time: every change can rename other voices
}

// NewService creates a voice service.
func NewService(db *gorm.DB, embedder Embedder) *Service {
	return &Service{db: db, embedder: embedder}
}

// Suggestion is a person a voice could belong to.
type Suggestion struct {
	PersonID uint   `json:"person_id"`
	Name     string `json:"name"`
	Percent  int    `json:"percent"`
}

// UnnamedVoice is one voice that needs a name. It can occur in several recordings.
type UnnamedVoice struct {
	IDs        []uint      `json:"ids"` // the first is the one that is played
	JobID      string      `json:"job_id"`
	Title      string      `json:"title"`
	Speaker    string      `json:"speaker"`
	Quote      string      `json:"quote"`
	Seconds    float64     `json:"seconds"`
	Recordings int         `json:"recordings"`
	Suggestion *Suggestion `json:"suggestion"`
}

// KnownPerson is a person with the number of recordings they are named in.
type KnownPerson struct {
	ID         uint   `json:"id"`
	Name       string `json:"name"`
	Confirmed  int    `json:"confirmed"`
	Recordings int    `json:"recordings"`
}

// Overview is everything the voices screen shows.
type Overview struct {
	Unnamed []UnnamedVoice `json:"unnamed"`
	People  []KnownPerson  `json:"people"`
	Waiting int            `json:"waiting"` // recordings whose voices are not read yet
}

// Overview returns the voices that need a name and the people that are known.
func (s *Service) Overview(ctx context.Context) (*Overview, error) {
	db := s.db.WithContext(ctx)
	var samples []models.VoiceSample
	if err := db.Find(&samples).Error; err != nil {
		return nil, err
	}
	var people []models.Person
	if err := db.Order("name COLLATE NOCASE").Find(&people).Error; err != nil {
		return nil, err
	}
	var jobs []struct {
		ID    string
		Title *string
	}
	if err := db.Model(&models.TranscriptionJob{}).Select("id, title").Find(&jobs).Error; err != nil {
		return nil, err
	}
	titles := map[string]string{}
	for _, job := range jobs {
		titles[job.ID] = "Untitled recording"
		if job.Title != nil && *job.Title != "" {
			titles[job.ID] = *job.Title
		}
	}

	names := map[uint]string{}
	for _, p := range people {
		names[p.ID] = p.Name
	}
	recordings, confirmed := map[uint]map[string]bool{}, map[uint]int{}
	var pending []models.VoiceSample
	for _, v := range samples {
		if v.Status == models.VoicePending && titles[v.TranscriptionJobID] != "" {
			pending = append(pending, v)
		}
		if v.PersonID != nil {
			if v.Status == models.VoiceConfirmed {
				confirmed[*v.PersonID]++
			}
			if titles[v.TranscriptionJobID] == "" {
				continue // deleted recording
			}
			if recordings[*v.PersonID] == nil {
				recordings[*v.PersonID] = map[string]bool{}
			}
			recordings[*v.PersonID][v.TranscriptionJobID] = true
		}
	}

	overview := &Overview{Unnamed: []UnnamedVoice{}, People: []KnownPerson{}}
	prints := personPrints(samples)
	for _, group := range groupVoices(pending) {
		lead := group[0]
		voice := UnnamedVoice{
			JobID: lead.TranscriptionJobID, Title: titles[lead.TranscriptionJobID],
			Speaker: lead.Speaker, Quote: lead.Quote, Seconds: lead.Seconds,
		}
		in := map[string]bool{}
		for _, v := range group {
			voice.IDs = append(voice.IDs, v.ID)
			in[v.TranscriptionJobID] = true
		}
		voice.Recordings = len(in)
		if id, match := bestPerson(&lead, prints); match >= SuggestPercent {
			voice.Suggestion = &Suggestion{PersonID: id, Name: names[id], Percent: match}
		}
		overview.Unnamed = append(overview.Unnamed, voice)
	}
	sort.SliceStable(overview.Unnamed, func(i, j int) bool {
		a, b := overview.Unnamed[i], overview.Unnamed[j]
		if (a.Suggestion != nil) != (b.Suggestion != nil) {
			return a.Suggestion != nil
		}
		return a.Recordings > b.Recordings
	})
	for _, p := range people {
		overview.People = append(overview.People, KnownPerson{
			ID: p.ID, Name: p.Name, Confirmed: confirmed[p.ID], Recordings: len(recordings[p.ID]),
		})
	}
	waiting, err := s.waiting(ctx)
	if err != nil {
		return nil, err
	}
	overview.Waiting = len(waiting)
	return overview, nil
}

// Name says who a voice is. This trains the person, and names every other
// unnamed voice that now clearly matches.
func (s *Service) Name(ctx context.Context, sampleID uint, name string) error {
	return s.change(ctx, func(tx *gorm.DB) error {
		var sample models.VoiceSample
		if err := first(tx, &sample, sampleID); err != nil {
			return err
		}
		person, err := findOrCreatePerson(tx, name)
		if err != nil {
			return err
		}
		return assign(tx, &sample, person, models.VoiceConfirmed)
	})
}

// Reject says that voices are not a given person.
func (s *Service) Reject(ctx context.Context, sampleIDs []uint, personID uint) error {
	return s.change(ctx, func(tx *gorm.DB) error {
		var samples []models.VoiceSample
		if err := tx.Where("id IN ? AND status = ?", sampleIDs, models.VoicePending).Find(&samples).Error; err != nil {
			return err
		}
		for i := range samples {
			if !slices.Contains(samples[i].NotPeople, personID) {
				samples[i].NotPeople = append(samples[i].NotPeople, personID)
				if err := tx.Save(&samples[i]).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// Ignore stops asking about voices.
func (s *Service) Ignore(ctx context.Context, sampleIDs []uint) error {
	return s.change(ctx, func(tx *gorm.DB) error {
		return tx.Model(&models.VoiceSample{}).
			Where("id IN ? AND status = ?", sampleIDs, models.VoicePending).
			Update("status", models.VoiceIgnored).Error
	})
}

// RenamePerson changes a name everywhere. The name of another person merges the two.
func (s *Service) RenamePerson(ctx context.Context, personID uint, name string) error {
	name, err := cleanName(name)
	if err != nil {
		return err
	}
	return s.change(ctx, func(tx *gorm.DB) error {
		var person, other models.Person
		if err := first(tx, &person, personID); err != nil {
			return err
		}
		target := person
		err := tx.Where("name = ? COLLATE NOCASE AND id <> ?", name, personID).First(&other).Error
		switch {
		case err == nil:
			target = other
			if err := tx.Delete(&person).Error; err != nil {
				return err
			}
		case errors.Is(err, gorm.ErrRecordNotFound):
			target.Name = name
			if err := tx.Save(&target).Error; err != nil {
				return err
			}
		default:
			return err
		}
		var samples []models.VoiceSample
		if err := tx.Where("person_id = ?", personID).Find(&samples).Error; err != nil {
			return err
		}
		for i := range samples {
			if err := assign(tx, &samples[i], &target, samples[i].Status); err != nil {
				return err
			}
		}
		return nil
	})
}

// ForgetPerson removes a person and their voiceprint. Names in recordings stay.
func (s *Service) ForgetPerson(ctx context.Context, personID uint) error {
	return s.change(ctx, func(tx *gorm.DB) error {
		var person models.Person
		if err := first(tx, &person, personID); err != nil {
			return err
		}
		// Voiceprints that outlived their recording have no other use.
		if err := tx.Where("person_id = ? AND transcription_job_id NOT IN (?)", personID,
			tx.Model(&models.TranscriptionJob{}).Select("id")).Delete(&models.VoiceSample{}).Error; err != nil {
			return err
		}
		if err := tx.Model(&models.VoiceSample{}).Where("person_id = ?", personID).
			Updates(map[string]any{"person_id": nil, "status": models.VoiceIgnored}).Error; err != nil {
			return err
		}
		return tx.Delete(&person).Error
	})
}

// NamesEdited learns from names that were typed in the rename dialog of a recording.
// before holds the names from before the edit; unchanged names teach nothing new.
func (s *Service) NamesEdited(ctx context.Context, jobID string, before, after []models.SpeakerMapping) error {
	old := map[string]string{}
	for _, m := range before {
		old[m.OriginalSpeaker] = m.CustomName
	}
	return s.change(ctx, func(tx *gorm.DB) error {
		for _, m := range after {
			if m.CustomName == old[m.OriginalSpeaker] {
				continue
			}
			var sample models.VoiceSample
			err := tx.Where("transcription_job_id = ? AND speaker = ?", jobID, m.OriginalSpeaker).First(&sample).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				continue // not read yet: the scan picks the name up
			} else if err != nil {
				return err
			}
			if isRealName(m.CustomName, m.OriginalSpeaker) {
				person, err := findOrCreatePerson(tx, m.CustomName)
				if err != nil {
					return err
				}
				if err := assign(tx, &sample, person, models.VoiceConfirmed); err != nil {
					return err
				}
			} else if sample.PersonID != nil {
				// The name was taken away, so it was wrong.
				sample.NotPeople = append(sample.NotPeople, *sample.PersonID)
				sample.PersonID, sample.Status = nil, models.VoicePending
				if err := tx.Save(&sample).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// JobDeleted removes the voices of a deleted recording, except the voiceprints a person
// was learned from: deleting old recordings must not make Scriberr forget people.
func (s *Service) JobDeleted(ctx context.Context, jobID string) error {
	return s.change(ctx, func(tx *gorm.DB) error {
		if err := tx.Where("transcription_job_id = ? AND status <> ?", jobID, models.VoiceConfirmed).
			Delete(&models.VoiceSample{}).Error; err != nil {
			return err
		}
		return tx.Where("transcription_job_id = ?", jobID).Delete(&models.VoiceScan{}).Error
	})
}

// Clip returns where to find a few seconds of a voice.
func (s *Service) Clip(ctx context.Context, sampleID uint) (audioPath string, start, end float64, err error) {
	var sample models.VoiceSample
	if err := first(s.db.WithContext(ctx), &sample, sampleID); err != nil {
		return "", 0, 0, err
	}
	var job models.TranscriptionJob
	if err := s.db.WithContext(ctx).Select("audio_path").First(&job, "id = ?", sample.TranscriptionJobID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			err = ErrNotFound
		}
		return "", 0, 0, err
	}
	return job.AudioPath, sample.ClipStart, sample.ClipEnd, nil
}

// change runs fn and then names every pending voice that clearly matches a person.
func (s *Service) change(ctx context.Context, fn func(tx *gorm.DB) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := fn(tx); err != nil {
			return err
		}
		return nameMatches(tx)
	})
}

func nameMatches(tx *gorm.DB) error {
	var samples []models.VoiceSample
	if err := tx.Where("status IN ?", []models.VoiceStatus{models.VoicePending, models.VoiceConfirmed}).
		Find(&samples).Error; err != nil {
		return err
	}
	prints := personPrints(samples)
	for i := range samples {
		if samples[i].Status != models.VoicePending {
			continue
		}
		id, match := bestPerson(&samples[i], prints)
		if match < AutoPercent {
			continue
		}
		var person models.Person
		if err := first(tx, &person, id); err != nil {
			return err
		}
		if err := assign(tx, &samples[i], &person, models.VoiceAuto); err != nil {
			return err
		}
	}
	return nil
}

// assign links a voice to a person and shows the name in the recording.
func assign(tx *gorm.DB, sample *models.VoiceSample, person *models.Person, status models.VoiceStatus) error {
	sample.PersonID, sample.Status = &person.ID, status
	sample.NotPeople = slices.DeleteFunc(sample.NotPeople, func(id uint) bool { return id == person.ID })
	if err := tx.Save(sample).Error; err != nil {
		return err
	}
	var jobs int64
	if err := tx.Model(&models.TranscriptionJob{}).Where("id = ?", sample.TranscriptionJobID).Count(&jobs).Error; err != nil {
		return err
	}
	if jobs == 0 {
		return nil // the recording was deleted; only the voiceprint is left
	}
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "transcription_job_id"}, {Name: "original_speaker"}},
		DoUpdates: clause.AssignmentColumns([]string{"custom_name", "updated_at"}),
	}).Omit(clause.Associations).Create(&models.SpeakerMapping{
		TranscriptionJobID: sample.TranscriptionJobID,
		OriginalSpeaker:    sample.Speaker,
		CustomName:         person.Name,
	}).Error
}

func findOrCreatePerson(tx *gorm.DB, name string) (*models.Person, error) {
	name, err := cleanName(name)
	if err != nil {
		return nil, err
	}
	var person models.Person
	err = tx.Where("name = ? COLLATE NOCASE", name).First(&person).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		person = models.Person{Name: name}
		err = tx.Create(&person).Error
	}
	return &person, err
}

func first(tx *gorm.DB, dest any, id uint) error {
	err := tx.First(dest, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	}
	return err
}

var speakerLabel = regexp.MustCompile(`(?i)^(speaker|unknown)[\s_-]*\d*$`)

func cleanName(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" || len([]rune(name)) > 100 || speakerLabel.MatchString(name) {
		return "", ErrBadName
	}
	return name, nil
}

// isRealName tells a person's name from a label such as SPEAKER_00.
func isRealName(name, label string) bool {
	_, err := cleanName(name)
	return err == nil && name != label
}
