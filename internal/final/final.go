// Package final makes the transcript that people read: what the model heard, with the
// corrected words and with every sentence given to the person who said it.
package final

import (
	"regexp"
	"strings"
	"unicode"

	"scriberr/internal/transcription/interfaces"
)

// Fix replaces words that were heard wrong.
type Fix struct {
	Start, End float64
	Heard      string
	Answer     string
	Everywhere bool // the same mistake in the whole recording
}

// Move gives a part of a voice to someone else.
type Move struct {
	Speaker    string // the voice it is in
	Start, End float64
	Name       string
	Label      string // the voice of that person in this recording, if there is one
}

// Key is a word without capitals and without signs around it.
func Key(text string) string {
	words := strings.Fields(strings.ToLower(strings.ReplaceAll(text, "’", "'")))
	for i, w := range words {
		words[i] = strings.TrimFunc(w, isSign)
	}
	return strings.Join(words, " ")
}

func isSign(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }

// Words returns the timed words of each segment, or nil when they are not the same words.
func Words(t *interfaces.TranscriptResult) [][]interfaces.TranscriptWord {
	var timed []interfaces.TranscriptWord
	last := 0.0
	for _, w := range t.WordSegments {
		for _, part := range strings.Fields(w.Word) {
			w.Word = part
			if w.Start == 0 && w.End == 0 { // the aligner could not place this word
				w.Start, w.End = last, last
			}
			last = w.End
			timed = append(timed, w)
		}
	}
	list, at := make([][]interfaces.TranscriptWord, len(t.Segments)), 0
	for i, seg := range t.Segments {
		said := strings.Fields(seg.Text)
		if at+len(said) > len(timed) {
			return nil
		}
		for j, word := range said {
			if timed[at+j].Word != word {
				return nil
			}
		}
		list[i] = timed[at : at+len(said) : at+len(said)]
		at += len(said)
	}
	if at != len(timed) {
		return nil
	}
	return list
}

// Build changes the transcript into the one that people read.
func Build(t *interfaces.TranscriptResult, fixes []Fix, moves []Move) {
	if len(fixes)+len(moves) == 0 {
		return
	}
	words := Words(t)
	var segments []interfaces.TranscriptSegment
	var timed []interfaces.TranscriptWord
	for i, seg := range t.Segments {
		if words == nil {
			segments = append(segments, moveWhole(fixText(seg, fixes), moves))
			continue
		}
		said, changed := fixWords(words[i], fixes)
		if changed {
			seg.Text = text(said)
		}
		parts := moveWords(seg, said, moves)
		segments = append(segments, parts...)
		timed = append(timed, said...)
	}
	t.Segments = segments
	if words != nil {
		t.WordSegments = timed
	}
	all := make([]string, len(segments))
	for i, seg := range segments {
		all[i] = strings.TrimSpace(seg.Text)
	}
	t.Text = strings.Join(all, " ")
}

func text(words []interfaces.TranscriptWord) string {
	all := make([]string, len(words))
	for i, w := range words {
		all[i] = w.Word
	}
	return strings.Join(all, " ")
}

func fixWords(words []interfaces.TranscriptWord, fixes []Fix) ([]interfaces.TranscriptWord, bool) {
	var out []interfaces.TranscriptWord
	changed := false
	for i := 0; i < len(words); {
		used := 0
		for _, fix := range fixes {
			n := len(strings.Fields(fix.Heard))
			if n == 0 || i+n > len(words) {
				continue
			}
			part := words[i : i+n]
			here := part[0].Start < fix.End && part[n-1].End > fix.Start
			key, owner := Key(text(part)), ""
			if base, ok := strings.CutSuffix(key, "'s"); ok && key != Key(fix.Heard) {
				key, owner = base, "'s"
			}
			if key != Key(fix.Heard) || (!here && !fix.Everywhere) {
				continue
			}
			out = append(out, replace(part, fix.Answer, owner)...)
			used, changed = n, true
			break
		}
		if used == 0 {
			out = append(out, words[i])
			used = 1
		}
		i += used
	}
	return out, changed
}

// replace puts other words in the time of the old ones and keeps the signs around them.
func replace(old []interfaces.TranscriptWord, answer, ending string) []interfaces.TranscriptWord {
	first, last := old[0].Word, old[len(old)-1].Word
	before := first[:len(first)-len(strings.TrimLeftFunc(first, isSign))]
	after := last[len(strings.TrimRightFunc(last, isSign)):]
	said := strings.Fields(answer)
	start, end := old[0].Start, old[len(old)-1].End
	step := (end - start) / float64(len(said))
	out := make([]interfaces.TranscriptWord, len(said))
	for i, word := range said {
		out[i] = old[min(i, len(old)-1)]
		out[i].Word, out[i].Score = word, 1
		out[i].Start, out[i].End = start+float64(i)*step, start+float64(i+1)*step
	}
	out[0].Word = before + out[0].Word
	out[len(out)-1].Word += ending + after
	return out
}

// fixText is for transcripts without the time of every word.
func fixText(seg interfaces.TranscriptSegment, fixes []Fix) interfaces.TranscriptSegment {
	for _, fix := range fixes {
		if !fix.Everywhere && (seg.Start >= fix.End || seg.End <= fix.Start) {
			continue
		}
		pattern, err := regexp.Compile(`(?i)(^|[^\pL\pN])` + regexp.QuoteMeta(fix.Heard) + `($|[^\pL\pN])`)
		if err != nil {
			continue
		}
		seg.Text = pattern.ReplaceAllString(seg.Text, "${1}"+strings.ReplaceAll(fix.Answer, "$", "$$")+"${2}")
	}
	return seg
}

func (m Move) give(seg *interfaces.TranscriptSegment) {
	label := m.Label
	if label == "" {
		label = m.Name
	}
	seg.Speaker, seg.Name = &label, m.Name
}

func inVoice(seg *interfaces.TranscriptSegment, moves []Move) []Move {
	var found []Move
	for _, m := range moves {
		if seg.Speaker != nil && m.Speaker == *seg.Speaker && m.Start < seg.End && m.End > seg.Start {
			found = append(found, m)
		}
	}
	return found
}

// moveWhole gives a whole sentence away when most of it was moved.
func moveWhole(seg interfaces.TranscriptSegment, moves []Move) interfaces.TranscriptSegment {
	most, part := -1, 0.0
	found := inVoice(&seg, moves)
	for i, m := range found {
		if shared := min(m.End, seg.End) - max(m.Start, seg.Start); shared > part {
			most, part = i, shared
		}
	}
	if most >= 0 && part >= (seg.End-seg.Start)/2 {
		found[most].give(&seg)
	}
	return seg
}

// moveWords cuts a sentence where another person was found.
func moveWords(seg interfaces.TranscriptSegment, words []interfaces.TranscriptWord, moves []Move) []interfaces.TranscriptSegment {
	found := inVoice(&seg, moves)
	if len(found) == 0 || len(words) == 0 {
		return []interfaces.TranscriptSegment{seg}
	}
	var out []interfaces.TranscriptSegment
	last, from := -2, 0
	flush := func(to int) {
		if last == -2 {
			return
		}
		part := seg
		part.Text = text(words[from:to])
		part.Start, part.End = words[from].Start, words[to-1].End
		if from == 0 {
			part.Start = seg.Start
		}
		if to == len(words) {
			part.End = seg.End
		}
		if last >= 0 {
			found[last].give(&part)
			for i := from; i < to; i++ {
				words[i].Speaker = part.Speaker
			}
		}
		out = append(out, part)
	}
	for i, w := range words {
		mid, now := (w.Start+w.End)/2, -1
		for j, m := range found {
			if mid >= m.Start && mid <= m.End {
				now = j
				break
			}
		}
		if now != last {
			flush(i)
			last, from = now, i
		}
	}
	flush(len(words))
	return out
}

// Alike tells how much two words look like each other, from 0 to 1.
func Alike(a, b string) float64 {
	x, y := []rune(strings.ReplaceAll(a, " ", "")), []rune(strings.ReplaceAll(b, " ", ""))
	if len(x) == 0 || len(y) == 0 {
		return 0
	}
	row := make([]int, len(y)+1)
	for j := range row {
		row[j] = j
	}
	for i := range x {
		last := row[0]
		row[0] = i + 1
		for j := range y {
			cost := last
			if x[i] != y[j] {
				cost++
			}
			last = row[j+1]
			row[j+1] = min(cost, row[j]+1, row[j+1]+1)
		}
	}
	return 1 - float64(row[len(y)])/float64(max(len(x), len(y)))
}
