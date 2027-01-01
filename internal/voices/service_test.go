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
	voices map[string]map[string][]adapters.ClipPrint // audio path -> label -> clips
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
	fake := &fakeEmbedder{voices: map[string]map[string][]adapters.ClipPrint{}}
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
	prints := map[string][]adapters.ClipPrint{}
	for label, v := range speakers {
		prints[label] = []adapters.ClipPrint{{End: seconds, Embedding: v}}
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

// clips makes five-second clips of a voice, each with the given voiceprint.
func clips(prints ...[]float32) []adapters.ClipPrint {
	var out []adapters.ClipPrint
	for i, p := range prints {
		out = append(out, adapters.ClipPrint{Start: float64(i * 10), End: float64(i*10 + 5), Embedding: p})
	}
	return out
}

func (f *fixture) clipJob(id string, speakers map[string][]adapters.ClipPrint) {
	f.job(id, nil)
	f.fake.voices[id] = speakers
	f.scan()
}

func (f *fixture) clipsOf(job, label string) []models.VoiceClip {
	var found []models.VoiceClip
	require.NoError(f, f.db.Where("sample_id = ?", f.sample(job, label).ID).Order("start").Find(&found).Error)
	return found
}

func (f *fixture) person(name string) *PersonDetail {
	for _, p := range f.overview().People {
		if p.Name == name {
			detail, err := f.s.Person(ctx, p.ID)
			require.NoError(f, err)
			return detail
		}
	}
	require.Fail(f, "no person "+name)
	return nil
}

func TestClipsOfAnotherPersonDoNotSpoilAVoice(t *testing.T) {
	f := setup(t)
	kelv, chris := voice(1, 0.95, 1), voice(2, 0.95, 2)
	f.clipJob("a", map[string][]adapters.ClipPrint{"SPEAKER_00": clips(kelv, chris, kelv, kelv, kelv)})
	v := f.sample("a", "SPEAKER_00")
	require.InDelta(t, 1, similarity(v.Embedding, kelv), 0.001)
	require.Equal(t, 20.0, v.Seconds)
	// The clip that is played must be the main voice.
	require.NotEqual(t, f.clipsOf("a", "SPEAKER_00")[1].ID, f.overview().Unnamed[0].Clips[0])
}

func TestNameThatDoesNotFitIsHeldBackUntilChecked(t *testing.T) {
	f := setup(t)
	kelv, chris := voice(1, 0.95, 1), voice(2, 0.95, 2)
	for _, job := range []string{"k1", "k2", "wrong"} {
		f.job(job, map[string][]float32{"SPEAKER_00": kelv})
	}
	f.job("c1", map[string][]float32{"SPEAKER_00": chris})
	f.scan()
	require.NoError(t, f.s.Name(ctx, f.sample("k1", "SPEAKER_00").ID, "Kelv"))
	require.NoError(t, f.s.Name(ctx, f.sample("c1", "SPEAKER_00").ID, "Chris"))
	require.NoError(t, f.s.Name(ctx, f.sample("wrong", "SPEAKER_00").ID, "Chris"))

	doubts := f.overview().Doubts
	require.Len(t, doubts, 1)
	require.Equal(t, "wrong", doubts[0].JobID)
	require.Equal(t, "Chris", doubts[0].Name)
	require.Equal(t, "Kelv", doubts[0].SoundsLike.Name)
	f.job("c2", map[string][]float32{"SPEAKER_00": chris})
	f.job("k3", map[string][]float32{"SPEAKER_00": kelv})
	f.scan()
	require.Equal(t, "Chris", f.name("c2", "SPEAKER_00")) // the wrong voice taught nothing
	require.Equal(t, "Kelv", f.name("k3", "SPEAKER_00"))

	require.NoError(t, f.s.Name(ctx, doubts[0].ID, "Chris")) // keep the name
	require.Empty(t, f.overview().Doubts)
	require.NoError(t, f.s.Name(ctx, doubts[0].ID, "Kelv"))
	require.Empty(t, f.overview().Doubts)
	require.False(t, f.sample("wrong", "SPEAKER_00").Settled)
}

func TestAutomaticNamesFollowCorrections(t *testing.T) {
	f := setup(t)
	f.job("a", map[string][]float32{"SPEAKER_00": voice(1, 0.95, 1)})
	f.job("b", map[string][]float32{"SPEAKER_00": voice(1, 0.95, 2)})
	f.scan()
	require.NoError(t, f.s.Name(ctx, f.sample("a", "SPEAKER_00").ID, "Ana"))
	require.Equal(t, "Ana", f.name("b", "SPEAKER_00"))
	require.NoError(t, f.s.Name(ctx, f.sample("a", "SPEAKER_00").ID, "Beth")) // Ana was a mistake
	require.Equal(t, "Beth", f.name("b", "SPEAKER_00"))
}

func TestAnswersAboutClips(t *testing.T) {
	f := setup(t)
	anna, beth := voice(1, 0.95, 1), voice(2, 0.95, 2)
	f.clipJob("a", map[string][]adapters.ClipPrint{"SPEAKER_00": clips(anna, anna, anna, beth)})
	f.clipJob("b", map[string][]adapters.ClipPrint{"SPEAKER_00": clips(beth, beth, beth)})
	require.NoError(t, f.s.Name(ctx, f.sample("a", "SPEAKER_00").ID, "Anna"))
	require.NoError(t, f.s.Name(ctx, f.sample("b", "SPEAKER_00").ID, "Beth"))

	detail := f.person("Anna")
	require.Len(t, detail.Voices, 1)
	require.Len(t, detail.Voices[0].Clips, 4)
	require.True(t, detail.Voices[0].Clips[3].Check)
	require.Equal(t, "Beth", detail.Voices[0].Clips[3].SoundsLike)
	require.False(t, detail.Voices[0].Clips[0].Check)
	require.Equal(t, 1, f.overview().People[0].ToCheck)

	// No: the clip leaves Anna. Yes with a name: it goes to Beth.
	stray := detail.Voices[0].Clips[3].ID
	require.NoError(t, f.s.MarkClip(ctx, stray, models.ClipNo, detail.ID, ""))
	detail = f.person("Anna")
	require.Len(t, detail.Voices[0].Clips, 3)
	require.Len(t, detail.Voices[0].Removed, 1)
	require.Zero(t, f.overview().People[0].ToCheck)
	require.NoError(t, f.s.MarkClip(ctx, stray, models.ClipYes, 0, "beth"))
	require.Empty(t, f.person("Anna").Voices[0].Removed)
	require.Len(t, f.person("Beth").Voices, 2)
	require.Equal(t, 2, f.overview().People[1].Recordings)
	require.Equal(t, "Anna", f.name("a", "SPEAKER_00"))

	// Answers survive reading the recording again.
	require.NoError(t, f.db.Model(&models.VoiceScan{}).Where("1 = 1").UpdateColumn("version", 1).Error)
	f.scan()
	require.Equal(t, models.ClipYes, f.clipsOf("a", "SPEAKER_00")[3].Verdict)
	require.Equal(t, models.VoiceConfirmed, f.sample("a", "SPEAKER_00").Status)
	require.Len(t, f.overview().People, 2)

	// When no clip is left, the recording loses the name.
	for _, c := range f.person("Anna").Voices[0].Clips {
		require.NoError(t, f.s.MarkClip(ctx, c.ID, models.ClipNo, detail.ID, ""))
	}
	require.Empty(t, f.name("a", "SPEAKER_00"))
	require.Equal(t, models.VoicePending, f.sample("a", "SPEAKER_00").Status)

	require.ErrorIs(t, f.s.MarkClip(ctx, f.clipsOf("b", "SPEAKER_00")[0].ID, models.ClipYes, 0, ""), ErrBadAnswer)
	require.ErrorIs(t, f.s.MarkClip(ctx, 999, models.ClipNo, 1, ""), ErrNotFound)
	_, err := f.s.Person(ctx, 999)
	require.ErrorIs(t, err, ErrNotFound)
}

func TestRejectTakesTheNameFromARecording(t *testing.T) {
	f := setup(t)
	f.job("a", map[string][]float32{"SPEAKER_00": voice(1, 0.95, 1)})
	f.job("b", map[string][]float32{"SPEAKER_00": voice(1, 0.95, 2)})
	f.scan()
	require.NoError(t, f.s.Name(ctx, f.sample("a", "SPEAKER_00").ID, "Anna"))
	b := f.sample("b", "SPEAKER_00")
	require.Equal(t, models.VoiceAuto, b.Status)
	require.NoError(t, f.s.Reject(ctx, []uint{b.ID}, *b.PersonID))
	require.Empty(t, f.name("b", "SPEAKER_00"))
	require.Equal(t, models.VoicePending, f.sample("b", "SPEAKER_00").Status)
	require.Equal(t, "Anna", f.name("a", "SPEAKER_00"))
}

func TestUndoRejectBringsEverythingBack(t *testing.T) {
	f := setup(t)
	anna := voice(1, 0.95, 1)
	f.clipJob("a", map[string][]adapters.ClipPrint{"SPEAKER_00": clips(anna, anna, anna)})
	id := f.sample("a", "SPEAKER_00").ID
	require.NoError(t, f.s.Name(ctx, id, "Anna"))
	require.NoError(t, f.s.Name(ctx, id, "Anna")) // sure
	person := f.person("Anna").ID
	require.NoError(t, f.s.MarkClip(ctx, f.clipsOf("a", "SPEAKER_00")[0].ID, models.ClipYes, person, ""))
	require.NoError(t, f.s.Reject(ctx, []uint{id}, person))
	require.Empty(t, f.person("Anna").Voices)

	require.NoError(t, f.s.Undo(ctx, id))
	v := f.sample("a", "SPEAKER_00")
	require.Equal(t, models.VoiceConfirmed, v.Status)
	require.True(t, v.Settled)
	require.Empty(t, v.NotPeople)
	require.Equal(t, "Anna", f.name("a", "SPEAKER_00"))
	require.Equal(t, models.ClipYes, f.clipsOf("a", "SPEAKER_00")[0].Verdict)
	require.ErrorIs(t, f.s.Undo(ctx, id), ErrNotFound)
}

func TestFindLooksAgain(t *testing.T) {
	f := setup(t)
	f.job("a", map[string][]float32{"SPEAKER_00": voice(1, 0.95, 1), "SPEAKER_01": voice(2, 0.95, 1)})
	f.job("b", map[string][]float32{"SPEAKER_00": voice(1, 0.95, 2)})
	f.job("c", map[string][]float32{"SPEAKER_00": voice(3, 0.95, 3)})
	f.scan()
	require.NoError(t, f.s.Name(ctx, f.sample("a", "SPEAKER_00").ID, "Anna"))
	require.NoError(t, f.s.Name(ctx, f.sample("a", "SPEAKER_01").ID, "Beth"))
	person := f.person("Anna").ID
	a, b, c := f.sample("a", "SPEAKER_00").ID, f.sample("b", "SPEAKER_00").ID, f.sample("c", "SPEAKER_00").ID

	// Every recording was rejected, so nothing is left to compare with.
	require.NoError(t, f.s.Reject(ctx, []uint{a}, person))
	require.NoError(t, f.s.Reject(ctx, []uint{b}, person))
	require.Empty(t, f.person("Anna").Voices)
	found, err := f.s.Find(ctx, person)
	require.NoError(t, err)
	require.Equal(t, 2, found)
	require.Len(t, f.person("Anna").Voices, 2)
	require.Equal(t, models.VoiceAuto, f.sample("a", "SPEAKER_00").Status)
	require.Equal(t, "Beth", f.name("a", "SPEAKER_01"))

	// With a known voice, only a rejected voice that sounds like it comes back.
	require.NoError(t, f.s.Name(ctx, a, "Anna"))
	require.NoError(t, f.s.Reject(ctx, []uint{b, c}, person))
	found, err = f.s.Find(ctx, person)
	require.NoError(t, err)
	require.Equal(t, 1, found)
	require.Equal(t, "Anna", f.name("b", "SPEAKER_00"))
	require.Empty(t, f.name("c", "SPEAKER_00"))
	_, err = f.s.Find(ctx, 999)
	require.ErrorIs(t, err, ErrNotFound)
}

func TestClipsInTheVoiceOfSomeoneElseAreOffered(t *testing.T) {
	f := setup(t)
	anna, beth := voice(1, 0.95, 1), voice(2, 0.95, 2)
	f.clipJob("a", map[string][]adapters.ClipPrint{"SPEAKER_00": clips(anna, anna, anna, beth)})
	f.clipJob("b", map[string][]adapters.ClipPrint{"SPEAKER_00": clips(beth, beth, beth)})
	require.NoError(t, f.s.Name(ctx, f.sample("a", "SPEAKER_00").ID, "Anna"))
	require.NoError(t, f.s.Name(ctx, f.sample("b", "SPEAKER_00").ID, "Beth"))

	offered := func() (found []PersonClip) {
		for _, v := range f.person("Beth").Voices {
			if !v.Named {
				found = append(found, v.Clips...)
			}
		}
		return found
	}
	require.Len(t, offered(), 1)
	require.True(t, offered()[0].Check)
	require.Equal(t, "Anna", offered()[0].FoundIn)
	own := f.person("Anna").Voices[0].Clips
	require.Less(t, own[3].Fit, own[0].Fit)

	require.NoError(t, f.s.MarkClip(ctx, offered()[0].ID, models.ClipNo, f.person("Beth").ID, ""))
	require.Empty(t, offered())
	require.Len(t, f.person("Anna").Voices[0].Clips, 4)
}

func TestUndoNameRemovesAPersonAddedByMistake(t *testing.T) {
	f := setup(t)
	f.job("a", map[string][]float32{"SPEAKER_00": voice(1, 0.95, 1)})
	f.job("b", map[string][]float32{"SPEAKER_00": voice(1, 0.95, 2)})
	f.scan()
	id := f.sample("a", "SPEAKER_00").ID
	require.NoError(t, f.s.Name(ctx, id, "Crhis"))
	require.Equal(t, "Crhis", f.name("b", "SPEAKER_00"))
	require.NoError(t, f.s.Undo(ctx, id))
	require.Empty(t, f.overview().People)
	require.Len(t, f.overview().Unnamed, 1)
	require.Empty(t, f.name("a", "SPEAKER_00"))
	require.Empty(t, f.name("b", "SPEAKER_00"))

	// Another name on a named voice: undo gives the first name back.
	require.NoError(t, f.s.Name(ctx, id, "Chris"))
	require.NoError(t, f.s.Name(ctx, id, "Anna"))
	require.NoError(t, f.s.Undo(ctx, id))
	require.Equal(t, "Chris", f.name("a", "SPEAKER_00"))
}

func TestChecksAskAboutVoicesFirstThenClips(t *testing.T) {
	f := setup(t)
	anna, beth := voice(1, 0.95, 1), voice(2, 0.95, 2)
	f.clipJob("a", map[string][]adapters.ClipPrint{"SPEAKER_00": clips(anna, anna, anna, beth)})
	f.clipJob("b", map[string][]adapters.ClipPrint{"SPEAKER_00": clips(beth, beth, beth)})
	require.NoError(t, f.s.Name(ctx, f.sample("a", "SPEAKER_00").ID, "Anna"))
	require.NoError(t, f.s.Name(ctx, f.sample("b", "SPEAKER_00").ID, "Beth"))
	f.job("c", map[string][]float32{"SPEAKER_00": voice(3, 0.95, 3)})
	f.scan()

	checks, err := f.s.Checks(ctx, "")
	require.NoError(t, err)
	require.Len(t, checks, 2)
	require.Equal(t, f.sample("c", "SPEAKER_00").ID, checks[0].Voice)
	require.Empty(t, checks[0].Person)
	require.Zero(t, checks[1].Voice)
	require.Equal(t, "Anna", checks[1].Person)
	require.Equal(t, []string{"Beth", "Anna"}, checks[1].Options)

	require.NoError(t, f.s.MarkClip(ctx, checks[1].Clips[0], models.ClipYes, 0, "Beth"))
	require.NoError(t, f.s.Name(ctx, checks[0].Voice, "Carl"))
	checks, err = f.s.Checks(ctx, "")
	require.NoError(t, err)
	require.Empty(t, checks)
}

func TestQuoteIsWhatTheClipSays(t *testing.T) {
	text := `{"segments":[{"start":0,"end":20,"text":"one two three","speaker":"A"}],
		"word_segments":[{"start":1,"end":2,"word":"one"},{"start":6,"end":7,"word":"two"},{"start":12,"end":13,"word":"three"}]}`
	require.Equal(t, "two", parseTranscript(&text).quote(5, 10))
	require.Empty(t, parseTranscript(nil).quote(0, 5))
}

func TestRecordingTellsWhoIsSure(t *testing.T) {
	f := setup(t)
	f.job("a", map[string][]float32{"SPEAKER_00": voice(1, 1, 0), "SPEAKER_01": voice(2, 1, 0)})
	f.scan()
	require.NoError(t, f.s.Name(ctx, f.sample("a", "SPEAKER_00").ID, "Kelv"))
	require.NoError(t, f.s.Name(ctx, f.sample("a", "SPEAKER_01").ID, "Andy"))
	require.NoError(t, f.s.SetMe(ctx, *f.sample("a", "SPEAKER_01").PersonID, true))
	require.NoError(t, f.s.SetMe(ctx, *f.sample("a", "SPEAKER_00").PersonID, true))

	f.job("b", map[string][]float32{
		"SPEAKER_00": voice(1, 0.95, 1), // sure
		"SPEAKER_01": voice(2, 0.70, 2), // a guess
		"SPEAKER_02": voice(3, 1, 0),    // new
	})
	f.job("c", nil)
	unread, err := f.s.Recording(ctx, "b")
	require.NoError(t, err)
	require.False(t, unread.Read)
	f.scan()

	b, err := f.s.Recording(ctx, "b")
	require.NoError(t, err)
	require.True(t, b.Read)
	require.Equal(t, "Kelv", b.Me)
	require.Equal(t, 2, b.Ask)
	require.Equal(t, []Certainty{Known, Unsure, Unknown}, []Certainty{b.Voices[0].Certainty, b.Voices[1].Certainty, b.Voices[2].Certainty})
	require.Equal(t, []string{"Kelv", "Andy", ""}, []string{b.Voices[0].Name, b.Voices[1].Name, b.Voices[2].Name})

	checks, err := f.s.Checks(ctx, "b")
	require.NoError(t, err)
	require.Len(t, checks, 2)
	require.True(t, checks[0].Unknown)
	none, err := f.s.Checks(ctx, "a")
	require.NoError(t, err)
	require.Empty(t, none)

	all, err := f.s.Recordings(ctx)
	require.NoError(t, err)
	require.Len(t, all, 3)
	_, err = f.s.Recording(ctx, "missing")
	require.ErrorIs(t, err, ErrNotFound)
}

func TestShortVoicesDoNotHoldARecording(t *testing.T) {
	f := setup(t)
	f.jobSeconds("a", 7, map[string][]float32{"SPEAKER_00": voice(1, 1, 0)})
	f.scan()
	a, err := f.s.Recording(ctx, "a")
	require.NoError(t, err)
	require.Zero(t, a.Ask)
	checks, err := f.s.Checks(ctx, "a") // but the user can still name it
	require.NoError(t, err)
	require.Len(t, checks, 1)
}

func TestUnknownVoiceGetsItsNameLater(t *testing.T) {
	f := setup(t)
	f.job("a", map[string][]float32{"SPEAKER_00": voice(1, 0.95, 1)})
	f.scan()
	id := f.sample("a", "SPEAKER_00").ID
	require.NoError(t, f.s.Ignore(ctx, []uint{id}))
	a, err := f.s.Recording(ctx, "a")
	require.NoError(t, err)
	require.Zero(t, a.Ask)
	require.Equal(t, Unknown, a.Voices[0].Certainty)

	require.NoError(t, f.s.Undo(ctx, id))
	require.Equal(t, models.VoicePending, f.sample("a", "SPEAKER_00").Status)
	require.NoError(t, f.s.Ignore(ctx, []uint{id}))

	f.job("b", map[string][]float32{"SPEAKER_00": voice(1, 0.95, 2)})
	f.scan()
	require.NoError(t, f.s.Name(ctx, f.sample("b", "SPEAKER_00").ID, "Matt"))
	require.Equal(t, "Matt", f.name("a", "SPEAKER_00"))
}

func TestMovedClipsAndMergedMe(t *testing.T) {
	f := setup(t)
	f.job("a", map[string][]float32{"SPEAKER_00": voice(1, 1, 0), "SPEAKER_01": voice(2, 1, 0)})
	f.fake.voices["a"]["SPEAKER_00"] = append(f.fake.voices["a"]["SPEAKER_00"], adapters.ClipPrint{Start: 60, End: 65, Embedding: voice(1, 0.9, 1)})
	f.scan()
	zero := f.sample("a", "SPEAKER_00")
	require.NoError(t, f.s.Name(ctx, zero.ID, "Kelv"))
	require.NoError(t, f.s.Name(ctx, f.sample("a", "SPEAKER_01").ID, "Andy"))
	var clip models.VoiceClip
	require.NoError(t, f.db.First(&clip, "sample_id = ? AND start = 60", zero.ID).Error)
	require.NoError(t, f.s.MarkClip(ctx, clip.ID, models.ClipYes, 0, "Andy"))
	a, err := f.s.Recording(ctx, "a")
	require.NoError(t, err)
	require.Equal(t, []MovedClip{{Speaker: "SPEAKER_00", Start: 60, End: 65, Name: "Andy"}}, a.Moved)

	kelv, andy := *f.sample("a", "SPEAKER_00").PersonID, *f.sample("a", "SPEAKER_01").PersonID
	require.NoError(t, f.s.SetMe(ctx, kelv, true))
	require.NoError(t, f.s.RenamePerson(ctx, kelv, "Andy"))
	p, err := f.s.Person(ctx, andy)
	require.NoError(t, err)
	require.True(t, p.Me)
}
