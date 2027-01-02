package voices

import (
	"cmp"
	"context"
	"slices"
	"time"

	"scriberr/internal/models"
)

// Score counts how the tested voices of a person or a device were named.
type Score struct {
	Name     string `json:"name"`
	Right    int    `json:"right"`
	Unsure   int    `json:"unsure"`   // Scriberr would ask
	Wrong    int    `json:"wrong"`    // Scriberr would give the name of someone else
	Untested int    `json:"untested"` // nothing, or only a few words, of the person in other recordings
}

// TestKind is what went wrong with a voice in the test.
type TestKind string

const (
	TestWrong    TestKind = "wrong"    // named after someone else
	TestStranger TestKind = "stranger" // named after someone else, if Scriberr did not know the person
	TestUnsure   TestKind = "unsure"   // not named
)

// TestVoice is a voice that did not get its own name in the test.
type TestVoice struct {
	Kind    TestKind  `json:"kind"`
	JobID   string    `json:"job_id"`
	Title   string    `json:"title"`
	Date    time.Time `json:"date"`
	Device  string    `json:"device"`
	Name    string    `json:"name"`
	Like    string    `json:"like"` // who it sounds like most
	Match   int       `json:"match"`
	Seconds float64   `json:"seconds"`
	Clips   []uint    `json:"clips"`
}

// Accuracy is how well Scriberr names voices that the user already named.
type Accuracy struct {
	Total          Score       `json:"total"`
	LowestOwn      int         `json:"lowest_own"`      // the worst match of a voice with its own person
	HighestOther   int         `json:"highest_other"`   // the best match of a voice with someone else
	Strangers      int         `json:"strangers"`       // voices tested as if Scriberr did not know the person
	StrangersNamed int         `json:"strangers_named"` // of these, how many got a name
	People         []Score     `json:"people"`
	Devices        []Score     `json:"devices"`
	Problems       []TestVoice `json:"problems"`
}

// Accuracy names every confirmed voice again and compares the answer with the user's.
// The whole recording of a voice is left out first: what the user said there, also about
// clips, would give the answer away. It changes nothing.
func (s *Service) Accuracy(ctx context.Context) (*Accuracy, error) {
	st, err := s.load(ctx)
	if err != nil {
		return nil, err
	}
	a := &Accuracy{People: []Score{}, Devices: []Score{}, Problems: []TestVoice{}}
	people, devices := map[string]*Score{}, map[string]*Score{}
	row := func(rows map[string]*Score, name string) *Score {
		if rows[name] == nil {
			rows[name] = &Score{Name: name}
		}
		return rows[name]
	}
	jobOf := map[uint]string{}
	for _, v := range st.samples {
		jobOf[v.ID] = v.TranscriptionJobID
	}
	// What the user taught, without one recording and, for the stranger test, without one person.
	without := func(job string, person uint) *knowledge {
		samples := []models.VoiceSample{}
		for _, v := range st.samples {
			if v.TranscriptionJobID != job && (v.PersonID == nil || *v.PersonID != person) {
				samples = append(samples, v)
			}
		}
		yes := []models.VoiceClip{}
		for id, clips := range st.clips {
			for _, c := range clips {
				if jobOf[id] != job && c.Verdict == models.ClipYes && *c.PersonID != person {
					yes = append(yes, c)
				}
			}
		}
		return learn(samples, yes)
	}

	lowest := 101
	for i := range st.samples {
		v := st.samples[i]
		if v.Status != models.VoiceConfirmed || v.PersonID == nil || v.Seconds < minAskSeconds {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		own, job := *v.PersonID, st.jobs[v.TranscriptionJobID]
		v.NotPeople = nil // also an answer of the user
		if job.Title == "" {
			job.Title = "Deleted recording"
		}
		if job.Device == "" {
			job.Device = "unknown"
		}
		problem := func(kind TestKind, like uint, match int) {
			clips, _ := show(st.clips[v.ID], &v)
			if clips == nil {
				clips = []uint{}
			}
			at := job.CreatedAt
			if job.RecordedAt != nil {
				at = *job.RecordedAt
			}
			a.Problems = append(a.Problems, TestVoice{
				Kind: kind, JobID: v.TranscriptionJobID, Title: job.Title, Date: at, Device: job.Device,
				Name: st.names[own], Like: st.names[like], Match: match, Seconds: v.Seconds, Clips: clips,
			})
		}

		known := without(v.TranscriptionJobID, 0)
		scores := []*Score{&a.Total, row(people, st.names[own]), row(devices, job.Device)}
		taught := 0.0
		for _, l := range known.lessons {
			if l.person == own {
				taught += l.weight
			}
		}
		if taught < minAskSeconds {
			for _, score := range scores {
				score.Untested++
			}
		} else {
			lowest = min(lowest, percent(similarity(v.Embedding, known.prints[own])))
			like, match := bestPerson(&v, known.prints)
			for _, score := range scores {
				switch {
				case match < AutoPercent:
					score.Unsure++
				case like == own:
					score.Right++
				default:
					score.Wrong++
				}
			}
			if match < AutoPercent {
				problem(TestUnsure, like, match)
			} else if like != own {
				problem(TestWrong, like, match)
			}
		}

		others := without(v.TranscriptionJobID, own)
		if len(others.prints) == 0 {
			continue
		}
		a.Strangers++
		for _, print := range others.prints {
			a.HighestOther = max(a.HighestOther, percent(similarity(v.Embedding, print)))
		}
		if like, match := bestPerson(&v, others.prints); match >= AutoPercent {
			a.StrangersNamed++
			problem(TestStranger, like, match)
		}
	}
	if lowest <= 100 {
		a.LowestOwn = lowest
	}
	for _, r := range people {
		a.People = append(a.People, *r)
	}
	for _, r := range devices {
		a.Devices = append(a.Devices, *r)
	}
	byName := func(x, y Score) int { return cmp.Compare(x.Name, y.Name) }
	slices.SortFunc(a.People, byName)
	slices.SortFunc(a.Devices, byName)
	order := map[TestKind]int{TestWrong: 0, TestStranger: 1, TestUnsure: 2}
	slices.SortStableFunc(a.Problems, func(x, y TestVoice) int {
		return cmp.Or(cmp.Compare(order[x.Kind], order[y.Kind]), cmp.Compare(y.Match, x.Match))
	})
	return a, nil
}
