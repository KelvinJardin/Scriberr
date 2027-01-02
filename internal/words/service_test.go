package words

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"scriberr/internal/database"
	"scriberr/internal/models"
	"scriberr/internal/transcription/adapters"
	"scriberr/internal/transcription/interfaces"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

var ctx = context.Background()

type fakeHearer struct {
	heard map[string]string // a word of the transcript -> what the second model hears around it
	parts int
	err   error
	words map[string][]interfaces.TranscriptWord
}

func (f *fakeHearer) Hear(_ context.Context, parts []adapters.SoundPart) ([]string, error) {
	f.parts += len(parts)
	if f.err != nil {
		return nil, f.err
	}
	out := make([]string, len(parts))
	for i, p := range parts {
		var said []string
		for _, w := range f.words[p.Audio] {
			if w.Start >= p.Start && w.End <= p.End {
				word := w.Word
				if other, ok := f.heard[strings.Trim(word, ".,")]; ok {
					word = other
				}
				said = append(said, word)
			}
		}
		out[i] = strings.Join(said, " ")
	}
	return out, nil
}

type fixture struct {
	*testing.T
	db   *gorm.DB
	s    *Service
	fake *fakeHearer
}

func setup(t *testing.T) *fixture {
	dir := t.TempDir()
	require.NoError(t, database.Initialize(filepath.Join(dir, "test.db")))
	t.Cleanup(func() { _ = database.Close() })
	english := "the\nwe\nuse\nportal\nfor\nclients\nof\nand\nthen\nsend\ninvoice\nvoice\nto\nthem\nlater\ntoday\nalways\nadd\nwords\nhello\nthere\nreceive\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "english"), []byte(english), 0600))
	fake := &fakeHearer{heard: map[string]string{}, words: map[string][]interfaces.TranscriptWord{}}
	return &fixture{t, database.DB, NewService(database.DB, fake, filepath.Join(dir, "english")), fake}
}

// job adds a recording of half a second for each word. A word with ? is uncertain.
func (f *fixture) job(id, text string) {
	t := interfaces.TranscriptResult{ModelUsed: "parakeet-tdt"}
	for i, w := range strings.Fields(text) {
		score := 0.95
		if strings.Contains(w, "?") {
			w, score = strings.ReplaceAll(w, "?", ""), 0.3
		}
		at := float64(i) / 2
		t.WordSegments = append(t.WordSegments, interfaces.TranscriptWord{Start: at, End: at + 0.4, Word: w, Score: score})
	}
	t.Segments = []interfaces.TranscriptSegment{{End: float64(len(t.WordSegments)) / 2, Text: strings.ReplaceAll(text, "?", "")}}
	body, err := json.Marshal(t)
	require.NoError(f, err)
	transcript, title := string(body), "Meeting "+id
	f.fake.words[id] = t.WordSegments
	require.NoError(f, f.db.Create(&models.TranscriptionJob{
		ID: id, Title: &title, Status: models.StatusCompleted, AudioPath: id, Transcript: &transcript,
	}).Error)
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

func (f *fixture) checks(job string) []Check {
	checks, err := f.s.Checks(ctx, job)
	require.NoError(f, err)
	return checks
}

func (f *fixture) fixes(job string) map[string]string {
	fixes, err := f.s.Fixes(ctx, job)
	require.NoError(f, err)
	out := map[string]string{}
	for _, x := range fixes {
		out[x.Heard] = x.Answer
	}
	return out
}

func TestUnknownWordIsAskedOnceAndFixedEverywhere(t *testing.T) {
	f := setup(t)
	require.NoError(t, f.s.Add(ctx, "Staffology"))
	f.job("one", "We use the Stathology, portal for clients and Stathology's portal today")
	f.job("two", "Then send them the stathology invoice")
	f.scan()

	checks := f.checks("")
	require.Len(t, checks, 1)
	c := checks[0]
	require.Equal(t, 3, c.Count)
	require.Equal(t, 2, c.Recordings)
	require.True(t, c.Unknown)
	require.Equal(t, []string{"Staffology"}, c.Options, "the name that looks like it, read back from the database")
	require.Len(t, f.checks("one"), 1)
	require.Equal(t, "Stathology", f.checks("one")[0].Heard)
	require.Equal(t, "We use the", f.checks("one")[0].Before)

	require.NoError(t, f.s.Answer(ctx, c.ID, models.WordFixed, " Staffology "))
	require.Empty(t, f.checks(""))
	require.Equal(t, map[string]string{"Stathology": "Staffology"}, f.fixes("one"))
	require.Equal(t, map[string]string{"stathology": "Staffology"}, f.fixes("two"))

	// The next recording needs no question.
	f.job("three", "Hello Stathology clients")
	f.scan()
	require.Empty(t, f.checks(""))
	require.Equal(t, map[string]string{"Stathology": "Staffology"}, f.fixes("three"))

	require.NoError(t, f.s.Undo(ctx, c.ID))
	require.Empty(t, f.fixes("one"))
	require.Empty(t, f.fixes("two"))
	require.Len(t, f.checks("two"), 1)
}

func TestRightAndIgnoredWords(t *testing.T) {
	f := setup(t)
	f.job("one", "We use Xero and blorp today")
	f.scan()
	checks := f.checks("")
	require.Len(t, checks, 2)
	byWord := map[string]uint{}
	for _, c := range checks {
		byWord[c.Heard] = c.ID
	}
	require.NoError(t, f.s.Answer(ctx, byWord["Xero"], models.WordRight, ""))
	require.NoError(t, f.s.Answer(ctx, byWord["blorp"], models.WordIgnored, ""))
	require.Equal(t, []string{"Xero"}, f.s.Listen(ctx), "nobody listens for an ignored word")

	f.job("two", "Then Xero and blorp later")
	f.scan()
	require.Empty(t, f.checks(""))

	require.NoError(t, f.s.Undo(ctx, byWord["Xero"]))
	require.Empty(t, f.s.Listen(ctx), "the undone answer takes its word along")
	// A second answer replaces the first one.
	require.NoError(t, f.s.Answer(ctx, byWord["blorp"], models.WordFixed, "Bloop"))
	require.Equal(t, map[string]string{"blorp": "Bloop"}, f.fixes("one"))
	dictionary, err := f.s.Dictionary(ctx)
	require.NoError(t, err)
	require.Len(t, dictionary.Terms, 1)
	require.Equal(t, "Bloop", dictionary.Terms[0].Text)
}

func TestUncertainWordIsOnlyAskedWhenTheSecondModelHearsSomethingElse(t *testing.T) {
	f := setup(t)
	f.fake.heard["voice"] = "invoice"
	f.fake.heard["receive"] = "received"
	f.job("one", "We always send the voice? to them and receive? them later? today and use the portal")
	f.scan()
	checks := f.checks("")
	require.Len(t, checks, 1, "later is the same, receive is only another form")
	require.Equal(t, "voice", checks[0].Heard)
	require.Equal(t, []string{"invoice"}, checks[0].Options)
	require.False(t, checks[0].Unknown)

	require.NoError(t, f.s.Answer(ctx, checks[0].ID, models.WordFixed, "invoice"))
	dictionary, err := f.s.Dictionary(ctx)
	require.NoError(t, err)
	require.Empty(t, dictionary.Terms, "a normal word does not belong in the dictionary")

	f.job("two", "Hello there voice portal")
	f.scan()
	require.Empty(t, f.fixes("two"), "a normal word is only wrong where it was wrong")
}

func TestSecondModelFails(t *testing.T) {
	f := setup(t)
	f.fake.err = errors.New("no model")
	f.job("one", "We use the Stathology portal")
	_, err := f.s.ScanNext(ctx)
	require.Error(t, err)
	more, err := f.s.ScanNext(ctx)
	require.NoError(t, err)
	require.False(t, more, "it waits before the next attempt")
	require.NoError(t, f.db.Model(&models.WordScan{}).Where("1 = 1").UpdateColumns(map[string]any{"attempts": maxAttempts - 1, "updated_at": "2020-01-01"}).Error)
	f.scan()
	require.Len(t, f.checks(""), 1, "then it asks without the second model")
}

func TestDeletedRecording(t *testing.T) {
	f := setup(t)
	f.job("one", "We use the Stathology portal and blorp")
	f.scan()
	for _, c := range f.checks("") {
		if c.Heard == "Stathology" {
			require.NoError(t, f.s.Answer(ctx, c.ID, models.WordFixed, "Staffology"))
		}
	}
	require.NoError(t, f.s.JobDeleted(ctx, "one"))
	require.NoError(t, f.db.Delete(&models.TranscriptionJob{}, "id = ?", "one").Error)
	require.Empty(t, f.checks(""))
	f.job("two", "Then the Stathology portal")
	f.scan()
	require.Equal(t, map[string]string{"Stathology": "Staffology"}, f.fixes("two"), "what the user taught stays")
}

func TestBadAnswers(t *testing.T) {
	f := setup(t)
	f.job("one", "We use blorp")
	f.scan()
	id := f.checks("")[0].ID
	require.ErrorIs(t, f.s.Answer(ctx, id, models.WordFixed, " . "), ErrBadWord)
	require.ErrorIs(t, f.s.Answer(ctx, id, models.WordAuto, "x"), ErrBadAnswer)
	require.ErrorIs(t, f.s.Answer(ctx, 99, models.WordRight, ""), ErrNotFound)
	require.ErrorIs(t, f.s.Remove(ctx, 99), ErrNotFound)
	require.ErrorIs(t, f.s.Add(ctx, strings.Repeat("x", 101)), ErrBadWord)
}

func TestCompare(t *testing.T) {
	words := strings.Fields("so we got the add words account for them")
	from, to, text, same := compare(words, 4, strings.Fields("so we got the AdWords account for them"), false)
	require.Equal(t, []any{4, 6, "AdWords", false}, []any{from, to, text, same})
	_, _, _, same = compare(words, 6, strings.Fields("we got the AdWords account, for"), false)
	require.True(t, same)
	_, _, text, same = compare(words, 4, strings.Fields("something else completely"), true)
	require.Equal(t, "", text)
	require.False(t, same)

	words = strings.Fields("they are in AdWords Dabby.")
	from, to, text, _ = compare(words, 3, strings.Fields("they are in Abu Dhabi."), true)
	require.Equal(t, []any{3, 5, "Abu Dhabi"}, []any{from, to, text})
	_, _, text, _ = compare(words, 3, strings.Fields("they are in Abu Dhabi."), false)
	require.Equal(t, "", text)
	_, _, text, _ = compare(words, 3, strings.Fields("they are in Abu Dhabi and then some more"), true)
	require.Equal(t, "", text, "too much: it is not the same place")
}

func TestKnownForms(t *testing.T) {
	v := vocabulary{map[string]bool{"that": true, "could": true, "work": true}, map[string]bool{"xero": true}}
	for _, key := range []string{"that'll", "couldn't", "could've", "xero's", "work-that", "ab", "b2b"} {
		require.True(t, v.has(key), key)
	}
	require.False(t, v.has("blorp'll"))
	require.False(t, v.has("work-blorp"))
}
