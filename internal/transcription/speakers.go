package transcription

import (
	"strings"

	"scriberr/internal/transcription/adapters"
	"scriberr/internal/transcription/interfaces"
)

// shortTurn is the time below which a change of speaker in the middle of a sentence is a
// mistake of the diarization, not another person.
const shortTurn = 0.5

// giveSentencesToSpeakers says who says every word, and cuts a sentence where someone else
// goes on. The sentences have to hold the timed words, in the same order.
func giveSentencesToSpeakers(t *interfaces.TranscriptResult, turns []interfaces.DiarizationSegment) {
	at := 0
	var segments []interfaces.TranscriptSegment
	for _, seg := range t.Segments {
		n := len(strings.Fields(seg.Text))
		if at+n > len(t.WordSegments) || n == 0 {
			break
		}
		words := t.WordSegments[at : at+n]
		at += n
		who := make([]string, n)
		for i, w := range words {
			who[i] = speakerAt(w.Start, w.End, turns)
		}
		settleShortTurns(words, who)
		from := 0
		for i := range words {
			if who[i] != "" {
				words[i].Speaker = &who[i]
			}
			if i+1 == n || who[i+1] != who[i] {
				segments = append(segments, adapters.Sentence(words[from:i+1]))
				from = i + 1
			}
		}
	}
	t.Segments = segments
}

// speakerAt finds who talks most in a time, or who is nearest when nobody does.
func speakerAt(start, end float64, turns []interfaces.DiarizationSegment) string {
	best, who := -1e9, ""
	for _, turn := range turns {
		// Above zero this is the shared time, below zero the distance.
		if shared := min(end, turn.End) - max(start, turn.Start); shared > best {
			best, who = shared, turn.Speaker
		}
	}
	return who
}

// settleShortTurns gives a word or two to the speaker of the rest of the sentence.
func settleShortTurns(words []interfaces.TranscriptWord, who []string) {
	for from := 0; from < len(who); {
		to := from + 1
		for to < len(who) && who[to] == who[from] {
			to++
		}
		if to-from < len(who) && words[to-1].End-words[from].Start < shortTurn && to-from <= 2 {
			neighbour := ""
			switch {
			case from > 0 && to < len(who) && who[from-1] == who[to]:
				neighbour = who[to] // in the middle
			case from == 0 && len(who)-to >= 4:
				neighbour = who[to]
			case to == len(who) && from >= 4:
				neighbour = who[from-1]
			}
			if neighbour != "" {
				for i := from; i < to; i++ {
					who[i] = neighbour
				}
			}
		}
		from = to
	}
}
