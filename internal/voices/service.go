// Package voices learns how people sound and names the speakers of new recordings.
package voices

import (
	"context"
	"errors"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"scriberr/internal/models"
	"scriberr/internal/transcription/adapters"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrNotFound means the voice or person does not exist (any more).
var ErrNotFound = errors.New("voice or person not found")

// ErrBadAnswer means the answer about a clip is not complete.
var ErrBadAnswer = errors.New("answer yes with a name, or no with a person")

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
	mu       sync.Mutex           // one change at a time: every change can rename other voices
	undo     map[uint]voiceBefore // by voice: how it was before the last answer; guarded by mu
}

// NewService creates a voice service.
func NewService(db *gorm.DB, embedder Embedder) *Service {
	return &Service{db: db, embedder: embedder, undo: map[uint]voiceBefore{}}
}

// Suggestion is a person a voice could belong to.
type Suggestion struct {
	PersonID uint   `json:"person_id"`
	Name     string `json:"name"`
	Percent  int    `json:"percent"`
}

// UnnamedVoice is one voice that needs a name. It can occur in several recordings.
type UnnamedVoice struct {
	IDs        []uint      `json:"ids"`
	Clips      []uint      `json:"clips"` // examples of the voice, the most typical first
	JobID      string      `json:"job_id"`
	Title      string      `json:"title"`
	Speaker    string      `json:"speaker"`
	Quote      string      `json:"quote"`
	Seconds    float64     `json:"seconds"`
	Recordings int         `json:"recordings"`
	Suggestion *Suggestion `json:"suggestion"`
}

// Doubt is a voice whose name does not fit its sound.
type Doubt struct {
	ID         uint       `json:"id"`
	Clips      []uint     `json:"clips"`
	JobID      string     `json:"job_id"`
	Title      string     `json:"title"`
	Quote      string     `json:"quote"`
	PersonID   uint       `json:"person_id"`
	Name       string     `json:"name"`
	SoundsLike Suggestion `json:"sounds_like"`
}

// KnownPerson is a person with the number of recordings they are named in.
type KnownPerson struct {
	ID         uint   `json:"id"`
	Name       string `json:"name"`
	Me         bool   `json:"me"` // the user
	Confirmed  int    `json:"confirmed"`
	Recordings int    `json:"recordings"`
	ToCheck    int    `json:"to_check"` // clips that may be someone else
}

// Overview is everything the voices page shows.
type Overview struct {
	Unnamed []UnnamedVoice `json:"unnamed"`
	Doubts  []Doubt        `json:"doubts"`
	People  []KnownPerson  `json:"people"`
	Waiting int            `json:"waiting"` // recordings whose voices are not read yet
}

// state is all voices, clips and people, and what can be learned from them.
type state struct {
	samples []models.VoiceSample
	clips   map[uint][]models.VoiceClip // by voice
	people  []models.Person
	names   map[uint]string
	jobs    map[string]recording
	*knowledge
}

type recording struct {
	ID         string
	Title      string
	Device     string
	Setting    string
	RecordedAt *time.Time
	CreatedAt  time.Time
}

func (s *Service) load(ctx context.Context) (*state, error) {
	db := s.db.WithContext(ctx)
	st := &state{clips: map[uint][]models.VoiceClip{}, names: map[uint]string{}, jobs: map[string]recording{}}
	if err := db.Find(&st.samples).Error; err != nil {
		return nil, err
	}
	var clips, yes []models.VoiceClip
	if err := db.Order("start").Find(&clips).Error; err != nil {
		return nil, err
	}
	for _, c := range clips {
		st.clips[c.SampleID] = append(st.clips[c.SampleID], c)
		if c.Verdict == models.ClipYes {
			yes = append(yes, c)
		}
	}
	if err := db.Order("name COLLATE NOCASE").Find(&st.people).Error; err != nil {
		return nil, err
	}
	for _, p := range st.people {
		st.names[p.ID] = p.Name
	}
	var jobs []recording
	if err := db.Model(&models.TranscriptionJob{}).
		Select("id, COALESCE(NULLIF(title, ''), 'Untitled recording') AS title, source_device AS device, source_setting AS setting, recorded_at, created_at").Scan(&jobs).Error; err != nil {
		return nil, err
	}
	for _, job := range jobs {
		st.jobs[job.ID] = job
	}
	st.knowledge = learn(st.samples, yes)
	for id, like := range st.suspects {
		like.Name = st.names[like.PersonID]
		st.suspects[id] = like
	}
	return st, nil
}

func clipIDs(clips []models.VoiceClip) []uint {
	ids := []uint{}
	for _, c := range clips {
		ids = append(ids, c.ID)
	}
	return ids
}

// Overview returns the voices that need an answer and the people that are known.
func (s *Service) Overview(ctx context.Context) (*Overview, error) {
	st, err := s.load(ctx)
	if err != nil {
		return nil, err
	}
	return s.overview(ctx, st)
}

func (s *Service) overview(ctx context.Context, st *state) (*Overview, error) {
	overview := &Overview{Unnamed: []UnnamedVoice{}, Doubts: []Doubt{}, People: []KnownPerson{}}
	recordings, confirmed, toCheck := map[uint]map[string]bool{}, map[uint]int{}, map[uint]int{}
	isIn := func(person uint, job string) {
		if recordings[person] == nil {
			recordings[person] = map[string]bool{}
		}
		recordings[person][job] = true
	}
	var pending []models.VoiceSample
	for _, v := range st.samples {
		job, exists := st.jobs[v.TranscriptionJobID]
		for _, c := range st.clips[v.ID] {
			if exists && c.Verdict == models.ClipYes {
				isIn(*c.PersonID, job.ID) // also when the voice has another name
			}
		}
		if v.Status == models.VoicePending && exists {
			pending = append(pending, v)
		}
		if v.PersonID == nil {
			continue
		}
		if v.Status == models.VoiceConfirmed {
			confirmed[*v.PersonID]++
		}
		if !exists {
			continue // deleted recording
		}
		isIn(*v.PersonID, job.ID)
		for _, c := range st.clips[v.ID] {
			if c.Verdict == models.ClipUnheard {
				if _, odd := st.otherPerson(&c, v.Embedding, *v.PersonID); odd {
					toCheck[*v.PersonID]++
				}
			}
		}
		if like, ok := st.suspects[v.ID]; ok {
			doubt := Doubt{
				ID: v.ID, JobID: job.ID, Title: job.Title, PersonID: *v.PersonID, Name: st.names[*v.PersonID], SoundsLike: like,
			}
			doubt.Clips, doubt.Quote = show(st.clips[v.ID], &v)
			overview.Doubts = append(overview.Doubts, doubt)
		}
	}

	for _, group := range groupVoices(pending) {
		lead := group[0]
		voice := UnnamedVoice{
			JobID: lead.TranscriptionJobID, Title: st.jobs[lead.TranscriptionJobID].Title,
			Speaker: lead.Speaker, Seconds: lead.Seconds,
		}
		voice.Clips, voice.Quote = show(st.clips[lead.ID], &lead)
		if len(voice.Clips) == 0 && len(st.clips[lead.ID]) > 0 {
			continue // the user already gave every clip to someone
		}
		in := map[string]bool{}
		for _, v := range group {
			voice.IDs = append(voice.IDs, v.ID)
			in[v.TranscriptionJobID] = true
		}
		voice.Recordings = len(in)
		if id, match := bestPerson(&lead, st.prints); match >= SuggestPercent {
			voice.Suggestion = &Suggestion{PersonID: id, Name: st.names[id], Percent: match}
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
	for _, p := range st.people {
		overview.People = append(overview.People, KnownPerson{
			ID: p.ID, Name: p.Name, Me: p.IsMe, Confirmed: confirmed[p.ID], Recordings: len(recordings[p.ID]), ToCheck: toCheck[p.ID],
		})
	}
	waiting, err := s.waiting(ctx)
	if err != nil {
		return nil, err
	}
	overview.Waiting = len(waiting)
	return overview, nil
}

// show picks clips to play for a voice, and the words of the first one.
func show(clips []models.VoiceClip, voice *models.VoiceSample) (ids []uint, quote string) {
	clips = slices.DeleteFunc(slices.Clone(clips), func(c models.VoiceClip) bool { return !belongs(&c, voice.PersonID) })
	best := examples(clips, voice.Embedding, 3)
	if len(best) > 0 {
		quote = best[0].Quote
	}
	return clipIDs(best), quote
}

// PersonClip is one clip on the page of a person.
type PersonClip struct {
	ID         uint               `json:"id"`
	Start      float64            `json:"start"`
	End        float64            `json:"end"`
	Quote      string             `json:"quote"`
	Verdict    models.ClipVerdict `json:"verdict"`
	Check      bool               `json:"check"`       // may be someone else
	SoundsLike string             `json:"sounds_like"` // who else, if known
	FoundIn    string             `json:"found_in"`    // whose voice it is in now, when this clip is only a guess
	Fit        float64            `json:"fit"`         // similarity to the person: the lowest need an ear first
}

// PersonVoice is what a person says in one recording.
type PersonVoice struct {
	ID         uint         `json:"id"`
	JobID      string       `json:"job_id"`
	Title      string       `json:"title"`
	Speaker    string       `json:"speaker"`
	Date       *time.Time   `json:"date"`
	Deleted    bool         `json:"deleted"`   // the recording is gone: clips cannot be played
	Named      bool         `json:"named"`     // false: only some clips are this person
	Confirmed  bool         `json:"confirmed"` // the user named it
	Match      int          `json:"match"`     // likeness to the rest of the person in percent; 0 if there is no other voice
	SoundsLike *Suggestion  `json:"sounds_like"`
	Clips      []PersonClip `json:"clips"`
	Removed    []PersonClip `json:"removed"`
}

// PersonDetail is everything the page of a person shows.
type PersonDetail struct {
	ID     uint          `json:"id"`
	Name   string        `json:"name"`
	Me     bool          `json:"me"`     // the user
	Voices []PersonVoice `json:"voices"` // newest recording first
}

// Person returns all clips of a person.
func (s *Service) Person(ctx context.Context, personID uint) (*PersonDetail, error) {
	st, err := s.load(ctx)
	if err != nil {
		return nil, err
	}
	name, ok := st.names[personID]
	if !ok {
		return nil, ErrNotFound
	}
	detail := &PersonDetail{ID: personID, Name: name, Voices: []PersonVoice{}}
	for _, p := range st.people {
		if p.ID == personID {
			detail.Me = p.IsMe
		}
	}
	for _, v := range st.samples {
		job, exists := st.jobs[v.TranscriptionJobID]
		voice := PersonVoice{
			ID: v.ID, JobID: v.TranscriptionJobID, Title: job.Title, Speaker: v.Speaker, Deleted: !exists,
			Named: v.PersonID != nil && *v.PersonID == personID, Clips: []PersonClip{}, Removed: []PersonClip{},
		}
		if exists {
			voice.Date = &job.CreatedAt
		} else {
			voice.Title = "Deleted recording"
		}
		// A recording must not vouch for itself when the person is known from others.
		print := st.prints[personID]
		for _, l := range st.lessons {
			if l.sample == v.ID && l.person == personID {
				print = st.without(l)
			}
		}
		if voice.Named {
			voice.Confirmed = v.Status == models.VoiceConfirmed
			if like, ok := st.suspects[v.ID]; ok {
				voice.SoundsLike = &like
			}
			if print != nil {
				voice.Match = percent(similarity(v.Embedding, print))
			}
		}
		if print == nil {
			print = v.Embedding
		}
		for _, c := range st.clips[v.ID] {
			about := c.PersonID != nil && *c.PersonID == personID
			clip := PersonClip{ID: c.ID, Start: c.Start, End: c.End, Quote: c.Quote, Verdict: c.Verdict, Fit: similarity(c.Embedding, print)}
			switch {
			case c.Verdict == models.ClipNo && about:
				voice.Removed = append(voice.Removed, clip)
			case c.Verdict == models.ClipYes && about:
				voice.Clips = append(voice.Clips, clip)
			case voice.Named && belongs(&c, &personID):
				other, odd := st.otherPerson(&c, v.Embedding, personID)
				clip.Verdict, clip.Check, clip.SoundsLike = models.ClipUnheard, odd, st.names[other]
				voice.Clips = append(voice.Clips, clip)
			case !voice.Named && exists && c.Verdict == models.ClipUnheard:
				// A few sentences of this person can be in the voice of someone else.
				holder := uint(0)
				clip.FoundIn = "an unnamed voice"
				if v.PersonID != nil {
					holder = *v.PersonID
					clip.FoundIn = st.names[holder]
				}
				if other, _ := st.otherPerson(&c, v.Embedding, holder); other == personID {
					clip.Check = true
					voice.Clips = append(voice.Clips, clip)
				}
			}
		}
		if voice.Named || len(voice.Clips)+len(voice.Removed) > 0 {
			detail.Voices = append(detail.Voices, voice)
		}
	}
	sort.SliceStable(detail.Voices, func(i, j int) bool {
		a, b := detail.Voices[i].Date, detail.Voices[j].Date
		return a != nil && (b == nil || a.After(*b))
	})
	return detail, nil
}

// MarkClip stores what the user says about one clip. Yes needs a name, which can be a
// person other than the one the voice is named after. No needs a person. An empty
// verdict takes the answer back.
func (s *Service) MarkClip(ctx context.Context, clipID uint, verdict models.ClipVerdict, personID uint, name string) error {
	return s.change(ctx, func(tx *gorm.DB) error {
		var clip models.VoiceClip
		if err := first(tx, &clip, clipID); err != nil {
			return err
		}
		var sample models.VoiceSample
		if err := first(tx, &sample, clip.SampleID); err != nil {
			return err
		}
		clip.Verdict, clip.PersonID = verdict, nil
		switch {
		case verdict == models.ClipYes && name != "":
			person, err := findOrCreatePerson(tx, name)
			if err != nil {
				return err
			}
			clip.PersonID = &person.ID
		case (verdict == models.ClipYes || verdict == models.ClipNo) && personID != 0:
			var person models.Person
			if err := first(tx, &person, personID); err != nil {
				return err
			}
			clip.PersonID = &person.ID
		case verdict != models.ClipUnheard:
			return ErrBadAnswer
		}
		if err := tx.Save(&clip).Error; err != nil {
			return err
		}
		left, err := refresh(tx, &sample)
		if err != nil {
			return err
		}
		if left == 0 && sample.PersonID != nil {
			return unname(tx, &sample, true) // no clip is this person, so the name is wrong
		}
		return tx.Save(&sample).Error
	})
}

// Name says who a voice is. This trains the person, and names every other
// unnamed voice that now clearly matches.
func (s *Service) Name(ctx context.Context, sampleID uint, name string) error {
	var was voiceBefore
	return s.changeThen(ctx, func() { s.undo[sampleID] = was }, func(tx *gorm.DB) error {
		var sample models.VoiceSample
		if err := first(tx, &sample, sampleID); err != nil {
			return err
		}
		was = remember(&sample)
		var known, now int64
		if err := tx.Model(&models.Person{}).Count(&known).Error; err != nil {
			return err
		}
		person, err := findOrCreatePerson(tx, name)
		if err != nil {
			return err
		}
		if err := tx.Model(&models.Person{}).Count(&now).Error; err != nil {
			return err
		}
		was.created = now > known
		// The same name again means that the user is sure of it.
		sure := sample.Status == models.VoiceConfirmed && sample.PersonID != nil && *sample.PersonID == person.ID
		if err := assign(tx, &sample, person, models.VoiceConfirmed); err != nil {
			return err
		}
		return tx.Model(&sample).Update("settled", sure).Error
	})
}

// voiceBefore is a voice as it was before an answer of the user.
type voiceBefore struct {
	person    uint // 0: it had no name
	status    models.VoiceStatus
	settled   bool
	notPeople []uint
	yes       []uint // confirmed clips that the answer changed
	created   bool   // the answer added a new person
}

func remember(v *models.VoiceSample) voiceBefore {
	was := voiceBefore{status: v.Status, settled: v.Settled, notPeople: slices.Clone(v.NotPeople)}
	if v.PersonID != nil {
		was.person = *v.PersonID
	}
	return was
}

// Reject says that voices are not a given person. A voice with that name loses it.
func (s *Service) Reject(ctx context.Context, sampleIDs []uint, personID uint) error {
	before := map[uint]voiceBefore{}
	return s.changeThen(ctx, func() { maps.Copy(s.undo, before) }, func(tx *gorm.DB) error {
		var samples []models.VoiceSample
		if err := tx.Where("id IN ?", sampleIDs).Find(&samples).Error; err != nil {
			return err
		}
		for i := range samples {
			if samples[i].PersonID != nil {
				if *samples[i].PersonID != personID {
					continue // got another name in the meantime
				}
				was := remember(&samples[i])
				confirmed := tx.Model(&models.VoiceClip{}).
					Where("sample_id = ? AND person_id = ? AND verdict = ?", samples[i].ID, personID, models.ClipYes).
					Session(&gorm.Session{})
				if err := confirmed.Pluck("id", &was.yes).Error; err != nil {
					return err
				}
				before[samples[i].ID] = was
				if err := confirmed.Updates(map[string]any{"verdict": models.ClipUnheard, "person_id": nil}).Error; err != nil {
					return err
				}
				if err := unname(tx, &samples[i], true); err != nil {
					return err
				}
				continue
			}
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

// Undo takes back the last Name, Reject or Ignore of a voice.
func (s *Service) Undo(ctx context.Context, sampleID uint) error {
	return s.changeThen(ctx, func() { delete(s.undo, sampleID) }, func(tx *gorm.DB) error {
		was, ok := s.undo[sampleID]
		if !ok {
			return ErrNotFound
		}
		var sample models.VoiceSample
		if err := first(tx, &sample, sampleID); err != nil {
			return err
		}
		if was.person == 0 {
			if sample.PersonID == nil {
				return tx.Model(&sample).Update("status", was.status).Error // the user did not know who it is
			}
			person := *sample.PersonID
			if err := unname(tx, &sample, false); err != nil {
				return err
			}
			if err := tx.Model(&sample).Select("Status", "NotPeople").
				Updates(&models.VoiceSample{Status: was.status, NotPeople: was.notPeople}).Error; err != nil {
				return err
			}
			if was.created {
				return dropUnused(tx, person)
			}
			return nil
		}
		var person models.Person
		if err := first(tx, &person, was.person); err != nil {
			return err
		}
		if err := tx.Model(&models.VoiceClip{}).
			Where("sample_id = ? AND id IN ? AND verdict = ?", sampleID, was.yes, models.ClipUnheard).
			Updates(map[string]any{"verdict": models.ClipYes, "person_id": person.ID}).Error; err != nil {
			return err
		}
		sample.Settled, sample.NotPeople = was.settled, was.notPeople
		return assign(tx, &sample, &person, was.status)
	})
}

// dropUnused removes a person who was added by mistake, with the names that were given
// automatically because of it. Someone the user confirmed elsewhere stays.
func dropUnused(tx *gorm.DB, person uint) error {
	var uses int64
	if err := tx.Model(&models.VoiceSample{}).Where("person_id = ? AND status = ?", person, models.VoiceConfirmed).Count(&uses).Error; err != nil || uses > 0 {
		return err
	}
	if err := tx.Model(&models.VoiceClip{}).Where("person_id = ?", person).Count(&uses).Error; err != nil || uses > 0 {
		return err
	}
	var named []models.VoiceSample
	if err := tx.Where("person_id = ?", person).Find(&named).Error; err != nil {
		return err
	}
	for i := range named {
		if err := unname(tx, &named[i], false); err != nil {
			return err
		}
	}
	return tx.Delete(&models.Person{}, person).Error
}

// Find looks for a person in every voice that the user did not name, also in voices that
// were rejected or ignored before. It returns how many voices got the name. They are
// named automatically, so they teach nothing until the user confirms them.
func (s *Service) Find(ctx context.Context, personID uint) (int, error) {
	found := 0
	err := s.change(ctx, func(tx *gorm.DB) error {
		var person models.Person
		if err := first(tx, &person, personID); err != nil {
			return err
		}
		var samples []models.VoiceSample
		if err := tx.Find(&samples).Error; err != nil {
			return err
		}
		var yes []models.VoiceClip
		if err := tx.Where("verdict = ?", models.ClipYes).Find(&yes).Error; err != nil {
			return err
		}
		prints := learn(samples, yes).prints
		for i := range samples {
			v := samples[i]
			if v.PersonID != nil {
				continue // confirmed, or clearly someone else
			}
			rejected := slices.Contains(v.NotPeople, personID)
			v.NotPeople = slices.DeleteFunc(slices.Clone(v.NotPeople), func(id uint) bool { return id == personID })
			best, match := bestPerson(&v, prints)
			// With every recording rejected there is no voice left to compare with:
			// the rejected ones are then the only trace of this person.
			lost := rejected && prints[personID] == nil
			if !lost && (best != personID || match < SuggestPercent) {
				continue
			}
			if err := assign(tx, &v, &person, models.VoiceAuto); err != nil {
				return err
			}
			found++
		}
		return nil
	})
	return found, err
}

// Ignore stops asking about voices that the user does not know. They still get a name
// when they turn out to match someone.
func (s *Service) Ignore(ctx context.Context, sampleIDs []uint) error {
	before := map[uint]voiceBefore{}
	return s.changeThen(ctx, func() { maps.Copy(s.undo, before) }, func(tx *gorm.DB) error {
		var samples []models.VoiceSample
		if err := tx.Where("id IN ? AND status IN ?", sampleIDs, []models.VoiceStatus{models.VoicePending, models.VoiceAuto}).
			Find(&samples).Error; err != nil {
			return err
		}
		for i := range samples {
			v := &samples[i]
			before[v.ID] = remember(v)
			if v.PersonID != nil {
				if err := unname(tx, v, false); err != nil {
					return err
				}
			}
			if err := tx.Model(v).Update("status", models.VoiceIgnored).Error; err != nil {
				return err
			}
		}
		return nil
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
			if person.IsMe {
				if err := tx.Model(&target).Update("is_me", true).Error; err != nil {
					return err
				}
			}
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
		if err := tx.Model(&models.VoiceClip{}).Where("person_id = ?", personID).Update("person_id", target.ID).Error; err != nil {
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
		if err := deleteVoices(tx, "person_id = ? AND transcription_job_id NOT IN (?)", personID,
			tx.Model(&models.TranscriptionJob{}).Select("id")); err != nil {
			return err
		}
		if err := tx.Model(&models.VoiceClip{}).Where("person_id = ?", personID).
			Updates(map[string]any{"verdict": models.ClipUnheard, "person_id": nil}).Error; err != nil {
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
				// Someone who replaces an automatic name has the transcript in view and is sure.
				sample.Settled = sample.Status == models.VoiceAuto
				if err := assign(tx, &sample, person, models.VoiceConfirmed); err != nil {
					return err
				}
			} else if sample.PersonID != nil {
				// The name was taken away, so it was wrong.
				if err := unname(tx, &sample, true); err != nil {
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
		if err := deleteVoices(tx, "transcription_job_id = ? AND status <> ? AND id NOT IN (?)", jobID, models.VoiceConfirmed,
			tx.Model(&models.VoiceClip{}).Select("sample_id").Where("verdict = ?", models.ClipYes)); err != nil {
			return err
		}
		return tx.Where("transcription_job_id = ?", jobID).Delete(&models.VoiceScan{}).Error
	})
}

// Clip returns where to find the audio of a clip.
func (s *Service) Clip(ctx context.Context, clipID uint) (audioPath string, start, end float64, err error) {
	db := s.db.WithContext(ctx)
	var clip models.VoiceClip
	if err := first(db, &clip, clipID); err != nil {
		return "", 0, 0, err
	}
	var job models.TranscriptionJob
	if err := db.Select("audio_path").First(&job, "id = (?)",
		db.Model(&models.VoiceSample{}).Select("transcription_job_id").Where("id = ?", clip.SampleID)).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			err = ErrNotFound
		}
		return "", 0, 0, err
	}
	return job.AudioPath, clip.Start, clip.End, nil
}

// change runs fn and then brings the automatic names up to date.
func (s *Service) change(ctx context.Context, fn func(tx *gorm.DB) error) error {
	return s.changeThen(ctx, func() {}, fn)
}

// changeThen is change with a step that only runs after the change was saved.
func (s *Service) changeThen(ctx context.Context, saved func(), fn func(tx *gorm.DB) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := fn(tx); err != nil {
			return err
		}
		return nameMatches(tx)
	})
	if err == nil {
		saved()
	}
	return err
}

// nameMatches names every unnamed voice that clearly matches a person. It also looks again
// at automatic names, because an answer of the user can show that an earlier one was wrong.
func nameMatches(tx *gorm.DB) error {
	var samples []models.VoiceSample
	if err := tx.Find(&samples).Error; err != nil {
		return err
	}
	var yes []models.VoiceClip
	if err := tx.Where("verdict = ?", models.ClipYes).Find(&yes).Error; err != nil {
		return err
	}
	prints := learn(samples, yes).prints
	for i := range samples {
		v := &samples[i]
		if v.Status == models.VoiceConfirmed {
			continue
		}
		id, match := bestPerson(v, prints)
		switch {
		case match >= AutoPercent && (v.PersonID == nil || *v.PersonID != id):
			var person models.Person
			if err := first(tx, &person, id); err != nil {
				return err
			}
			if err := assign(tx, v, &person, models.VoiceAuto); err != nil {
				return err
			}
		case v.PersonID != nil && prints[*v.PersonID] != nil &&
			percent(similarity(v.Embedding, prints[*v.PersonID])) < SuggestPercent:
			if err := unname(tx, v, false); err != nil {
				return err
			}
		}
	}
	return nil
}

// refresh makes the voiceprint from the clips that count for the person the voice is
// named after. It returns how many there are, and leaves saving the voice to the caller.
func refresh(tx *gorm.DB, sample *models.VoiceSample) (int, error) {
	var clips []models.VoiceClip
	if err := tx.Where("sample_id = ?", sample.ID).Find(&clips).Error; err != nil {
		return 0, err
	}
	clips = slices.DeleteFunc(clips, func(c models.VoiceClip) bool { return !belongs(&c, sample.PersonID) })
	if len(clips) > 0 {
		sample.Embedding, sample.Seconds = voicePrint(clips)
	}
	return len(clips), nil
}

// unname takes the name of a voice away, in the recording too.
func unname(tx *gorm.DB, sample *models.VoiceSample, wrong bool) error {
	if wrong && !slices.Contains(sample.NotPeople, *sample.PersonID) {
		sample.NotPeople = append(sample.NotPeople, *sample.PersonID)
	}
	person := *sample.PersonID
	sample.PersonID, sample.Status, sample.Settled = nil, models.VoicePending, false
	if _, err := refresh(tx, sample); err != nil {
		return err
	}
	if err := tx.Save(sample).Error; err != nil {
		return err
	}
	return tx.Where("transcription_job_id = ? AND original_speaker = ? AND custom_name = (?)",
		sample.TranscriptionJobID, sample.Speaker, tx.Model(&models.Person{}).Select("name").Where("id = ?", person)).
		Delete(&models.SpeakerMapping{}).Error
}

// deleteVoices deletes voices with their clips.
func deleteVoices(tx *gorm.DB, query string, args ...any) error {
	if err := tx.Where("sample_id IN (?)", tx.Model(&models.VoiceSample{}).Select("id").Where(query, args...)).
		Delete(&models.VoiceClip{}).Error; err != nil {
		return err
	}
	return tx.Where(query, args...).Delete(&models.VoiceSample{}).Error
}

// assign links a voice to a person and shows the name in the recording.
func assign(tx *gorm.DB, sample *models.VoiceSample, person *models.Person, status models.VoiceStatus) error {
	sample.PersonID, sample.Status = &person.ID, status
	sample.NotPeople = slices.DeleteFunc(sample.NotPeople, func(id uint) bool { return id == person.ID })
	if _, err := refresh(tx, sample); err != nil {
		return err
	}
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
