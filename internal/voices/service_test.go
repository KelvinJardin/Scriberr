package voices

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"testing"
	"time"

	"scriberr/internal/database"
	"scriberr/internal/models"
	"scriberr/internal/transcription/adapters"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

var ctx = context.Background()

// voice is a unit vector whose similarity to person n's own direction is `like`.
// noise picks the direction of the rest, so two voices only share the person's part.
func voice(n int, like float64, noise int) []float32 {
	v := make([]float32, 64)
	v[n] = float32(like)
	v[20+noise] = float32(math.Sqrt(1 - like*like))
	return v
}

type fakeEmbedder struct {
	voices map[string]map[string]adapters.VoicePrint // audio path -> label -> voiceprint
	err    error
	calls  int
}

func (f *fakeEmbedder) Embed(_ context.Context, requests []adapters.VoiceRequest) ([]adapters.VoiceResult, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	var results []adapters.VoiceResult
	for _, r := range requests {
		results = append(results, adapters.VoiceResult{Speakers: f.voices[r.Audio]})
	}
	return results, nil
}

type fixture struct {
	*testing.T
	db    *gorm.DB
	s     *Service
	fake  *fakeEmbedder
	noise int
}

func setup(t *testing.T) *fixture {
	require.NoError(t, database.Initialize(filepath.Join(t.TempDir(), "test.db")))
	t.Cleanup(func() { _ = database.Close() })
	fake := &fakeEmbedder{voices: map[string]map[string]adapters.VoicePrint{}}
	return &fixture{T: t, db: database.DB, s: NewService(database.DB, fake), fake: fake}
}

func (f *fixture) job(id string, speakers map[string][]float32) {
	f.jobSeconds(id, 60, speakers)
}

func (f *fixture) jobSeconds(id string, seconds float64, speakers map[string][]float32) {
	title, transcript := "Meeting "+id, `{"segments":[{"start":0,"end":9,"text":" Hello there ","speaker":"SPEAKER_00"}]}`
	require.NoError(f, f.db.Create(&models.TranscriptionJob{
		ID: id, Title: &title, Status: models.StatusCompleted, AudioPath: id, Transcript: &transcript,
	}).Error)
	f.sounds(id, seconds, speakers)
}

func (f *fixture) sounds(id string, seconds float64, speakers map[string][]float32) {
	prints := map[string]adapters.VoicePrint{}
	for label, v := range speakers {
		prints[label] = adapters.VoicePrint{Embedding: v, Seconds: seconds, ClipEnd: 8}
	}
	f.fake.voices[id] = prints
}

func (f *fixture) scan() {
	for {
		more, err := f.s.ScanNext(ctx)
		require.NoError(f, err)
		if !more {
			return
		}
	}
}

func (f *fixture) overview() *Overview {
	o, err := f.s.Overview(ctx)
	require.NoError(f, err)
	return o
}

func (f *fixture) name(job, label string) string {
	var m models.SpeakerMapping
	err := f.db.Where("transcription_job_id = ? AND original_speaker = ?", job, label).First(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ""
	}
	require.NoError(f, err)
	return m.CustomName
}

func (f *fixture) sample(job, label string) models.VoiceSample {
	var v models.VoiceSample
	require.NoError(f, f.db.Where("transcription_job_id = ? AND speaker = ?", job, label).First(&v).Error)
	return v
}

func TestPercentMatchesMeasuredVoices(t *testing.T) {
	require.Less(t, percent(0.60), SuggestPercent) // different people
	require.GreaterOrEqual(t, percent(0.70), SuggestPercent)
	require.Less(t, percent(0.70), AutoPercent)
	require.GreaterOrEqual(t, percent(0.80), AutoPercent)
}

func TestOneNameCoversTheSameVoiceEverywhere(t *testing.T) {
	f := setup(t)
	f.job("a", map[string][]float32{"SPEAKER_00": voice(1, 0.95, 1), "SPEAKER_01": voice(2, 0.95, 2)})
	f.job("b", map[string][]float32{"SPEAKER_00": voice(1, 0.95, 3)})
	require.Equal(t, 2, f.overview().Waiting)
	f.scan()

	o := f.overview()
	require.Zero(t, o.Waiting)
	require.Len(t, o.Unnamed, 2)
	require.Equal(t, 2, o.Unnamed[0].Recordings)
	require.Nil(t, o.Unnamed[0].Suggestion)
	require.Equal(t, "Hello there", o.Unnamed[0].Quote)

	require.NoError(t, f.s.Name(ctx, o.Unnamed[0].IDs[0], "  Anna  Lee "))
	require.Equal(t, "Anna Lee", f.name("a", "SPEAKER_00"))
	require.Equal(t, "Anna Lee", f.name("b", "SPEAKER_00"))
	require.Empty(t, f.name("a", "SPEAKER_01"))
	o = f.overview()
	require.Len(t, o.Unnamed, 1)
	require.Equal(t, []KnownPerson{{ID: o.People[0].ID, Name: "Anna Lee", Confirmed: 1, Recordings: 2}}, o.People)
}

func TestThresholds(t *testing.T) {
	f := setup(t)
	f.job("a", map[string][]float32{"SPEAKER_00": voice(1, 1, 0)})
	f.scan()
	require.NoError(t, f.s.Name(ctx, f.sample("a", "SPEAKER_00").ID, "Anna"))

	f.job("sure", map[string][]float32{"SPEAKER_00": voice(1, 0.85, 1)})
	f.job("likely", map[string][]float32{"SPEAKER_00": voice(1, 0.70, 2)})
	f.job("other", map[string][]float32{"SPEAKER_00": voice(1, 0.50, 3)})
	f.jobSeconds("short", 7, map[string][]float32{"SPEAKER_00": voice(1, 0.95, 4)})
	f.jobSeconds("noise", 3, map[string][]float32{"SPEAKER_00": voice(5, 0.95, 5)})
	f.scan()

	require.Equal(t, "Anna", f.name("sure", "SPEAKER_00"))
	require.Equal(t, models.VoiceAuto, f.sample("sure", "SPEAKER_00").Status)
	unnamed := map[string]*Suggestion{}
	for _, v := range f.overview().Unnamed {
		unnamed[v.JobID] = v.Suggestion
	}
	require.Len(t, unnamed, 3) // three seconds of noise is not worth a question
	require.Equal(t, "Anna", unnamed["likely"].Name)
	require.InDelta(t, 80, unnamed["likely"].Percent, 5)
	require.Equal(t, AutoPercent-1, unnamed["short"].Percent)
	require.Nil(t, unnamed["other"])
}

func TestConfirmTrainsAndAutoDoesNot(t *testing.T) {
	f := setup(t)
	f.job("a", map[string][]float32{"SPEAKER_00": voice(1, 0.8, 1)})
	f.job("b", map[string][]float32{"SPEAKER_00": voice(1, 0.87, 2)})
	f.job("c", map[string][]float32{"SPEAKER_00": voice(1, 0.95, 3)})
	f.scan()
	require.NoError(t, f.s.Name(ctx, f.sample("a", "SPEAKER_00").ID, "Anna"))
	require.Equal(t, models.VoicePending, f.sample("b", "SPEAKER_00").Status) // 0.70: suggested
	require.Equal(t, models.VoiceAuto, f.sample("c", "SPEAKER_00").Status)    // 0.76: named

	f.job("d", map[string][]float32{"SPEAKER_00": voice(1, 0.9, 4)})
	f.scan()
	require.Equal(t, models.VoicePending, f.sample("d", "SPEAKER_00").Status) // 0.72: c did not train
	require.NoError(t, f.s.Name(ctx, f.sample("b", "SPEAKER_00").ID, "anna"))
	require.Equal(t, models.VoiceAuto, f.sample("d", "SPEAKER_00").Status) // b did
	require.Len(t, f.overview().People, 1)
}

func TestTwoSimilarPeopleAreNotNamedWithoutAsking(t *testing.T) {
	f := setup(t)
	mix := make([]float32, 64)
	mix[1], mix[2] = float32(math.Sqrt(0.5)), float32(math.Sqrt(0.5))
	near := func(n int) []float32 { // 0.9 similar to mix
		v := make([]float32, 64)
		for i := range mix {
			v[i] = mix[i] * 0.9
		}
		v[n] = float32(math.Sqrt(1 - 0.81))
		return v
	}
	f.job("a", map[string][]float32{"SPEAKER_00": near(10)})
	f.scan()
	require.NoError(t, f.s.Name(ctx, f.sample("a", "SPEAKER_00").ID, "Anna"))
	f.job("b", map[string][]float32{"SPEAKER_00": near(11)})
	f.scan()
	require.NoError(t, f.s.NamesEdited(ctx, "b", nil, []models.SpeakerMapping{{OriginalSpeaker: "SPEAKER_00", CustomName: "Beth"}}))
	f.job("c", map[string][]float32{"SPEAKER_00": mix})
	f.scan()
	require.Equal(t, models.VoicePending, f.sample("c", "SPEAKER_00").Status)
	require.Equal(t, AutoPercent-1, f.overview().Unnamed[0].Suggestion.Percent)
}

func TestRejectAndIgnore(t *testing.T) {
	f := setup(t)
	f.job("a", map[string][]float32{"SPEAKER_00": voice(1, 1, 0)})
	f.scan()
	require.NoError(t, f.s.Name(ctx, f.sample("a", "SPEAKER_00").ID, "Anna"))
	f.job("b", map[string][]float32{"SPEAKER_00": voice(1, 0.7, 1)})
	f.scan()
	v := f.overview().Unnamed[0]
	require.NoError(t, f.s.Reject(ctx, v.IDs, v.Suggestion.PersonID))
	v = f.overview().Unnamed[0]
	require.Nil(t, v.Suggestion)
	require.NoError(t, f.s.Ignore(ctx, v.IDs))
	require.Empty(t, f.overview().Unnamed)
}

func TestRenameDialogTeachesAndCorrects(t *testing.T) {
	f := setup(t)
	f.job("a", map[string][]float32{"SPEAKER_00": voice(1, 0.95, 1), "SPEAKER_01": voice(2, 0.95, 2)})
	f.job("b", map[string][]float32{"SPEAKER_00": voice(1, 0.95, 3)})
	f.scan()
	edit := func(before, after string) {
		require.NoError(t, f.s.NamesEdited(ctx, "a",
			[]models.SpeakerMapping{{OriginalSpeaker: "SPEAKER_00", CustomName: before}},
			[]models.SpeakerMapping{{OriginalSpeaker: "SPEAKER_00", CustomName: after}, {OriginalSpeaker: "SPEAKER_01", CustomName: "SPEAKER_01"}}))
	}
	edit("", "Anna")
	require.Equal(t, "Anna", f.name("b", "SPEAKER_00"))
	require.Equal(t, models.VoicePending, f.sample("a", "SPEAKER_01").Status)
	edit("Anna", "SPEAKER_00")
	a := f.sample("a", "SPEAKER_00")
	require.Equal(t, models.VoicePending, a.Status)
	require.Nil(t, a.PersonID)
}

func TestOldNamesTrainOnFirstScan(t *testing.T) {
	f := setup(t)
	f.job("a", map[string][]float32{"SPEAKER_00": voice(1, 0.95, 1), "SPEAKER_01": voice(2, 0.95, 2)})
	for label, name := range map[string]string{"SPEAKER_00": "Anna", "SPEAKER_01": "SPEAKER_01"} {
		require.NoError(t, f.db.Create(&models.SpeakerMapping{TranscriptionJobID: "a", OriginalSpeaker: label, CustomName: name}).Error)
	}
	f.scan()
	require.Equal(t, models.VoiceConfirmed, f.sample("a", "SPEAKER_00").Status)
	require.Equal(t, models.VoicePending, f.sample("a", "SPEAKER_01").Status)
	require.Len(t, f.overview().People, 1)
}

func TestTranscribeAgainFollowsTheVoice(t *testing.T) {
	f := setup(t)
	anna, beth := voice(1, 0.95, 1), voice(2, 0.95, 2)
	f.job("a", map[string][]float32{"SPEAKER_00": anna, "SPEAKER_01": beth})
	f.scan()
	require.NoError(t, f.s.Name(ctx, f.sample("a", "SPEAKER_00").ID, "Anna"))

	require.NoError(t, f.db.Create(&models.TranscriptionJobExecution{
		ID: "run2", TranscriptionJobID: "a", StartedAt: time.Now(), Status: models.StatusCompleted}).Error)
	f.sounds("a", 60, map[string][]float32{"SPEAKER_00": beth, "SPEAKER_01": anna})
	f.scan()
	require.Empty(t, f.name("a", "SPEAKER_00"))
	require.Equal(t, "Anna", f.name("a", "SPEAKER_01"))
	require.Equal(t, models.VoiceConfirmed, f.sample("a", "SPEAKER_01").Status)
}

func TestPeople(t *testing.T) {
	f := setup(t)
	f.job("a", map[string][]float32{"SPEAKER_00": voice(1, 0.95, 1), "SPEAKER_01": voice(2, 0.95, 2)})
	f.scan()
	require.NoError(t, f.s.Name(ctx, f.sample("a", "SPEAKER_00").ID, "Ana"))
	require.NoError(t, f.s.Name(ctx, f.sample("a", "SPEAKER_01").ID, "Beth"))
	ana := f.overview().People[0].ID

	require.NoError(t, f.s.RenamePerson(ctx, ana, "Anna"))
	require.Equal(t, "Anna", f.name("a", "SPEAKER_00"))
	require.NoError(t, f.s.RenamePerson(ctx, ana, "beth")) // merges
	require.Equal(t, "Beth", f.name("a", "SPEAKER_00"))
	people := f.overview().People
	require.Len(t, people, 1)
	require.Equal(t, 2, people[0].Confirmed)

	require.NoError(t, f.s.ForgetPerson(ctx, people[0].ID))
	require.Empty(t, f.overview().People)
	require.Empty(t, f.overview().Unnamed)
	require.Equal(t, "Beth", f.name("a", "SPEAKER_00"))

	require.ErrorIs(t, f.s.RenamePerson(ctx, 99, "X"), ErrNotFound)
	for _, bad := range []string{" ", "SPEAKER_03", "speaker 2"} {
		require.ErrorIs(t, f.s.Name(ctx, f.sample("a", "SPEAKER_00").ID, bad), ErrBadName)
	}
}

func TestDeletedRecordingKeepsThePerson(t *testing.T) {
	f := setup(t)
	f.job("a", map[string][]float32{"SPEAKER_00": voice(1, 0.95, 1), "SPEAKER_01": voice(2, 0.95, 2)})
	f.scan()
	require.NoError(t, f.s.Name(ctx, f.sample("a", "SPEAKER_00").ID, "Anna"))
	require.NoError(t, f.s.JobDeleted(ctx, "a"))
	require.NoError(t, f.db.Where("transcription_job_id = ?", "a").Delete(&models.SpeakerMapping{}).Error)
	require.NoError(t, f.db.Delete(&models.TranscriptionJob{}, "id = ?", "a").Error)

	o := f.overview()
	require.Empty(t, o.Unnamed)
	require.Zero(t, o.People[0].Recordings)
	require.NoError(t, f.s.RenamePerson(ctx, o.People[0].ID, "Annie"))
	require.Empty(t, f.name("a", "SPEAKER_00"))
	f.job("b", map[string][]float32{"SPEAKER_00": voice(1, 0.95, 3)})
	f.scan()
	require.Equal(t, "Annie", f.name("b", "SPEAKER_00"))

	require.NoError(t, f.s.ForgetPerson(ctx, o.People[0].ID))
	var left int64
	require.NoError(t, f.db.Model(&models.VoiceSample{}).Where("transcription_job_id = ?", "a").Count(&left).Error)
	require.Zero(t, left)
}

func TestFailedScanIsRetriedLater(t *testing.T) {
	f := setup(t)
	f.job("a", map[string][]float32{"SPEAKER_00": voice(1, 0.95, 1)})
	f.fake.err = fmt.Errorf("model not available")
	_, err := f.s.ScanNext(ctx)
	require.Error(t, err)
	f.fake.err = nil
	f.scan()
	require.Equal(t, 1, f.fake.calls) // too soon
	require.Equal(t, 1, f.overview().Waiting)
	require.NoError(t, f.db.Model(&models.VoiceScan{}).Where("1 = 1").UpdateColumn("updated_at", time.Now().Add(-6*time.Minute)).Error)
	f.scan()
	require.Equal(t, 2, f.fake.calls)
	require.Len(t, f.overview().Unnamed, 1)
}
