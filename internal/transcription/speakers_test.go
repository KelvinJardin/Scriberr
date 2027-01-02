package transcription

import (
	"strings"
	"testing"

	"scriberr/internal/transcription/interfaces"

	"github.com/stretchr/testify/require"
)

func TestGiveSentencesToSpeakers(t *testing.T) {
	build := func(sentences ...string) *interfaces.TranscriptResult {
		r, at := &interfaces.TranscriptResult{}, 0.0
		for _, s := range sentences {
			r.Segments = append(r.Segments, interfaces.TranscriptSegment{Text: s})
			for _, w := range strings.Fields(s) {
				r.WordSegments = append(r.WordSegments, interfaces.TranscriptWord{Start: at, End: at + 0.3, Word: w})
				at += 0.4
			}
		}
		return r
	}
	show := func(r *interfaces.TranscriptResult) (out []string) {
		for _, s := range r.Segments {
			out = append(out, *s.Speaker+": "+s.Text)
		}
		return out
	}
	turn := func(start, end float64, who string) interfaces.DiarizationSegment {
		return interfaces.DiarizationSegment{Start: start, End: end, Speaker: who}
	}

	r := build("one two three four five.", "six seven eight")
	giveSentencesToSpeakers(r, []interfaces.DiarizationSegment{turn(0, 0.75, "A"), turn(0.75, 9, "B")})
	require.Equal(t, []string{"A: one two", "B: three four five.", "B: six seven eight"}, show(r))

	r = build("one two three four five six")
	giveSentencesToSpeakers(r, []interfaces.DiarizationSegment{turn(0, 9, "A"), turn(0.79, 1.11, "B")})
	require.Equal(t, []string{"A: one two three four five six"}, show(r), "one word is a mistake")

	r = build("one two")
	giveSentencesToSpeakers(r, []interfaces.DiarizationSegment{turn(5, 6, "B"), turn(2, 3, "A")})
	require.Equal(t, []string{"A: one two"}, show(r), "nobody talks: the nearest one")

	r = build("one two")
	giveSentencesToSpeakers(r, nil)
	require.Len(t, r.Segments, 1)
	require.Equal(t, "one two", r.Segments[0].Text)
}
