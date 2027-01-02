package final

import (
	"strings"
	"testing"

	"scriberr/internal/transcription/interfaces"

	"github.com/stretchr/testify/require"
)

// transcript has one word for each second. Sentences are "SPEAKER: words".
func transcript(sentences ...string) *interfaces.TranscriptResult {
	t := &interfaces.TranscriptResult{}
	at := 0.0
	for _, s := range sentences {
		who, text, _ := strings.Cut(s, ": ")
		seg := interfaces.TranscriptSegment{Start: at, Text: " " + text, Speaker: &who}
		for _, w := range strings.Fields(text) {
			t.WordSegments = append(t.WordSegments, interfaces.TranscriptWord{Start: at, End: at + 0.9, Word: w, Speaker: &who})
			at++
		}
		seg.End = at - 0.1
		t.Segments = append(t.Segments, seg)
	}
	return t
}

func show(t *interfaces.TranscriptResult) []string {
	var out []string
	for _, s := range t.Segments {
		who := *s.Speaker
		if s.Name != "" {
			who += "=" + s.Name
		}
		out = append(out, who+": "+strings.TrimSpace(s.Text))
	}
	return out
}

func TestFixOneWordOrEverywhere(t *testing.T) {
	tr := transcript("A: The Stathology, portal is for Stathology's users.", "B: I like stathology.")
	Build(tr, []Fix{{Start: 1, End: 1.9, Heard: "Stathology", Answer: "Staffology"}}, nil)
	require.Equal(t, []string{"A: The Staffology, portal is for Stathology's users.", "B: I like stathology."}, show(tr))

	tr = transcript("A: The Stathology, portal is for Stathology's users.", "B: I like stathology.")
	Build(tr, []Fix{{Start: 1, End: 1.9, Heard: "Stathology", Answer: "Staffology", Everywhere: true}}, nil)
	require.Equal(t, []string{"A: The Staffology, portal is for Staffology's users.", "B: I like Staffology."}, show(tr))
	require.Equal(t, "The Staffology, portal is for Staffology's users. I like Staffology.", tr.Text)
	require.NotNil(t, Words(tr), "the timed words stay the words of the sentences")
}

func TestFixChangesTheNumberOfWords(t *testing.T) {
	tr := transcript("A: We use add words (daily).", "A: Then rectifile, ok.")
	Build(tr, []Fix{
		{Start: 2, End: 3.9, Heard: "add words", Answer: "AdWords"},
		{Start: 6, End: 6.9, Heard: "rectifile", Answer: "director file", Everywhere: true},
	}, nil)
	require.Equal(t, []string{"A: We use AdWords (daily).", "A: Then director file, ok."}, show(tr))
	words := Words(tr)
	require.Len(t, words[1], 4)
	require.InDelta(t, 6, words[1][1].Start, 0.01)
	require.InDelta(t, 6.9, words[1][2].End, 0.01)
}

func TestMoveCutsTheSentence(t *testing.T) {
	tr := transcript("A: one two three four five six", "B: seven eight")
	Build(tr, nil, []Move{{Speaker: "A", Start: 2, End: 4, Name: "Mhairi", Label: "B"}})
	require.Equal(t, []string{"A: one two", "B=Mhairi: three four", "A: five six", "B: seven eight"}, show(tr))
	require.Equal(t, 0.0, tr.Segments[0].Start)
	require.Equal(t, 2.0, tr.Segments[1].Start)
	require.InDelta(t, 5.9, tr.Segments[2].End, 0.01)

	tr = transcript("A: one two three")
	Build(tr, nil, []Move{{Speaker: "A", Start: 0, End: 9, Name: "Alexandra"}})
	require.Equal(t, []string{"Alexandra=Alexandra: one two three"}, show(tr), "a person without a voice of their own here")

	tr = transcript("A: one two three")
	Build(tr, nil, []Move{{Speaker: "B", Start: 0, End: 9, Name: "Alexandra"}})
	require.Equal(t, []string{"A: one two three"}, show(tr), "the clip is of another voice")
}

func TestWithoutTimedWords(t *testing.T) {
	tr := transcript("A: The $tathology portal costs more.", "A: Stathologys no.")
	tr.WordSegments = nil
	Build(tr, []Fix{{Start: 1, End: 2, Heard: "tathology", Answer: "$1 Staff", Everywhere: true}},
		[]Move{{Speaker: "A", Start: 0, End: 3, Name: "Mhairi"}})
	require.Equal(t, []string{"Mhairi=Mhairi: The $$1 Staff portal costs more.", "A: Stathologys no."}, show(tr))
}

func TestUnplacedWordsStay(t *testing.T) {
	tr := transcript("A: on 55k now")
	tr.WordSegments[1].Start, tr.WordSegments[1].End = 0, 0
	words := Words(tr)
	require.Equal(t, 0.9, words[0][1].Start)
	tr.WordSegments = tr.WordSegments[:2]
	require.Nil(t, Words(tr))
}
