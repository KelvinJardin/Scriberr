package voices

import (
	"cmp"
	"math"
	"slices"

	"scriberr/internal/models"
)

const (
	// AutoPercent is the match at which a voice is named without asking.
	AutoPercent = 90
	// SuggestPercent is the match at which a name is suggested.
	SuggestPercent = 70

	minAskSeconds  = 5.0  // shorter voices are mostly noise, so nobody is asked about them
	minAutoSeconds = 10.0 // shorter voices give unstable voiceprints: only suggest
	clearWinner    = 0.05 // similarity by which the best person must beat the next for auto naming

	maxWeight     = 60.0 // seconds of one voice that count
	loneMatch     = 0.66 // stands in for the other voices of a person who has only one
	suspectGap    = 0.10 // similarity by which another person must beat the named one

	// A clip of five seconds scores lower than a whole voice: 0.50-0.90 with its own
	// person, below 0.45 with others.
	oddClip       = 0.45
	clipLikeOther = 0.60

	// Similarity to percent. Measured on real meetings with the community-1 model:
	// different people stay below 0.60, the same person in two meetings scores 0.76-0.96.
	// This curve gives 70% at 0.66 and 90% at 0.76.
	curveMiddle = 0.597
	curveSlope  = 13.5
)

func similarity(a, b []float32) float64 {
	if len(a) != len(b) {
		return 0
	}
	var dot float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
	}
	return dot
}

func percent(similarity float64) int {
	return int(100 / (1 + math.Exp(-curveSlope*(similarity-curveMiddle))))
}

// unit scales a vector to length 1. It returns nil when there is nothing to scale.
func unit(sum []float64) []float32 {
	var norm float64
	for _, x := range sum {
		norm += x * x
	}
	if norm == 0 {
		return nil
	}
	norm = math.Sqrt(norm)
	v := make([]float32, len(sum))
	for i, x := range sum {
		v[i] = float32(x / norm)
	}
	return v
}

func addScaled(sum []float64, v []float32, weight float64) []float64 {
	if sum == nil {
		sum = make([]float64, len(v))
	}
	if len(sum) == len(v) {
		for i, x := range v {
			sum[i] += float64(x) * weight
		}
	}
	return sum
}

// voicePrint averages the clips of one voice. Clips that do not sound like the rest are
// left out: the diarization often puts a few sentences of another person in a voice.
func voicePrint(clips []models.VoiceClip) (print []float32, seconds float64) {
	average := func(keep []bool) ([]float32, float64) {
		var sum []float64
		var total float64
		for i, c := range clips {
			if keep == nil || keep[i] {
				sum = addScaled(sum, c.Embedding, c.End-c.Start)
				total += c.End - c.Start
			}
		}
		return unit(sum), total
	}
	print, seconds = average(nil)
	for range 3 {
		scores := make([]float64, len(clips))
		for i, c := range clips {
			scores[i] = similarity(c.Embedding, print)
		}
		sorted := slices.Sorted(slices.Values(scores))
		if len(sorted) == 0 {
			break
		}
		limit := max(oddClip, sorted[len(sorted)/2]-0.25)
		keep, kept := make([]bool, len(clips)), 0
		for i, score := range scores {
			if score >= limit {
				keep[i] = true
				kept++
			}
		}
		if kept == 0 || kept < len(clips)/2 {
			break // no clear main voice
		}
		print, seconds = average(keep)
	}
	return print, seconds
}

// examples picks the clips that show best how a voice sounds: typical and not too short.
func examples(clips []models.VoiceClip, print []float32, n int) []models.VoiceClip {
	clips = slices.Clone(clips)
	rank := func(c models.VoiceClip) float64 {
		score := similarity(c.Embedding, print)
		if c.End-c.Start < 3 {
			score -= 1
		}
		return score
	}
	slices.SortStableFunc(clips, func(a, b models.VoiceClip) int { return cmp.Compare(rank(b), rank(a)) })
	return clips[:min(n, len(clips))]
}

// belongs tells whether a clip counts for the person its voice is named after.
// A person of nil means that the voice has no name.
func belongs(c *models.VoiceClip, person *uint) bool {
	switch c.Verdict {
	case models.ClipYes:
		return person != nil && *c.PersonID == *person
	case models.ClipNo:
		return person == nil || *c.PersonID != *person
	}
	return true
}

// lesson is a voice or a clip that the user linked to a person.
type lesson struct {
	sample uint
	person uint
	print  []float32
	weight float64
}

// knowledge is how every person sounds.
type knowledge struct {
	lessons []lesson
	sums    map[uint][]float64
	prints  map[uint][]float32
	// Voices whose name does not fit their sound, with the person they sound like.
	// They teach nothing until the user has looked at them.
	suspects map[uint]Suggestion
}

// learn works out how people sound from what the user confirmed.
func learn(samples []models.VoiceSample, yes []models.VoiceClip) *knowledge {
	k := &knowledge{sums: map[uint][]float64{}, prints: map[uint][]float32{}, suspects: map[uint]Suggestion{}}
	named, settled := map[uint]uint{}, map[uint]bool{}
	distinct := map[uint]bool{} // people the user said are not the one they sound like
	for _, s := range samples {
		if s.Status == models.VoiceConfirmed && s.PersonID != nil {
			named[s.ID], settled[s.ID] = *s.PersonID, s.Settled
			if s.Settled {
				distinct[*s.PersonID] = true
			}
			// One long meeting must not drown out the others.
			k.add(lesson{s.ID, *s.PersonID, s.Embedding, min(s.Seconds, maxWeight)})
		}
	}
	addClip := func(c models.VoiceClip) {
		k.add(lesson{0, *c.PersonID, c.Embedding, c.End - c.Start})
	}
	for _, c := range yes {
		if named[c.SampleID] != *c.PersonID { // otherwise its voice teaches it already
			addClip(c)
		}
	}
	// Take out the worst voice first: a wrong one also makes the right ones look bad.
	for {
		worst, worstGap := -1, 0.0
		var like Suggestion
		for i, l := range k.lessons {
			if l.sample == 0 || settled[l.sample] {
				continue
			}
			own, rest := loneMatch, k.without(l)
			if rest != nil {
				own = similarity(l.print, rest)
			}
			for id, print := range k.prints {
				if id == l.person || (rest == nil && distinct[id]) {
					continue
				}
				score := similarity(l.print, print)
				if gap := score - own; percent(score) >= SuggestPercent && gap >= suspectGap && gap > worstGap {
					worst, worstGap, like = i, gap, Suggestion{PersonID: id, Percent: percent(score)}
				}
			}
		}
		if worst < 0 {
			return k
		}
		bad := k.lessons[worst]
		k.suspects[bad.sample] = like
		k.lessons = slices.Delete(k.lessons, worst, worst+1)
		k.set(bad.person, addScaled(k.sums[bad.person], bad.print, -bad.weight))
		for _, c := range yes {
			if c.SampleID == bad.sample && *c.PersonID == bad.person {
				addClip(c)
			}
		}
	}
}

func (k *knowledge) add(l lesson) {
	k.lessons = append(k.lessons, l)
	k.set(l.person, addScaled(k.sums[l.person], l.print, l.weight))
}

// set stores the sum of a person, or removes the person when no lesson is left.
func (k *knowledge) set(id uint, sum []float64) {
	if !slices.ContainsFunc(k.lessons, func(l lesson) bool { return l.person == id }) {
		delete(k.sums, id)
		delete(k.prints, id)
		return
	}
	k.sums[id], k.prints[id] = sum, unit(sum)
}

// without returns how a person sounds in every lesson but one, or nil if there is no other.
func (k *knowledge) without(out lesson) []float32 {
	if !slices.ContainsFunc(k.lessons, func(l lesson) bool { return l.person == out.person && l.sample != out.sample }) {
		return nil
	}
	return unit(addScaled(slices.Clone(k.sums[out.person]), out.print, -out.weight))
}

// otherPerson finds who a clip sounds like when that is clearly not its own person.
func (k *knowledge) otherPerson(c *models.VoiceClip, voice []float32, person uint) (other uint, odd bool) {
	own := similarity(c.Embedding, voice)
	if print := k.prints[person]; print != nil {
		own = max(own, similarity(c.Embedding, print))
	}
	best := 0.0
	for id, print := range k.prints {
		if score := similarity(c.Embedding, print); id != person && score > best {
			best, other = score, id
		}
	}
	if best >= clipLikeOther && best > own+suspectGap {
		return other, true
	}
	return 0, own < oddClip
}

// bestPerson finds who a voice sounds most like. The percent stays below AutoPercent
// when the voice is too short or two people sound almost equally close.
func bestPerson(s *models.VoiceSample, prints map[uint][]float32) (person uint, match int) {
	best, second := -1.0, -1.0
	for id, print := range prints {
		if slices.Contains(s.NotPeople, id) {
			continue
		}
		score := similarity(s.Embedding, print)
		if score > best || (score == best && id < person) {
			best, second, person = score, best, id
		} else if score > second {
			second = score
		}
	}
	if person == 0 {
		return 0, 0
	}
	match = percent(best)
	if s.Seconds < minAutoSeconds || best-second < clearWinner {
		match = min(match, AutoPercent-1)
	}
	return person, match
}

// groupVoices puts unnamed samples that are clearly the same voice together, so that
// one answer covers all of them. The first sample of a group has the most speech.
func groupVoices(pending []models.VoiceSample) [][]models.VoiceSample {
	pending = slices.Clone(pending)
	slices.SortStableFunc(pending, func(a, b models.VoiceSample) int {
		switch {
		case a.Seconds > b.Seconds:
			return -1
		case a.Seconds < b.Seconds:
			return 1
		}
		return 0
	})
	var groups [][]models.VoiceSample
	for _, s := range pending {
		if s.Seconds < minAskSeconds {
			break
		}
		joined := false
		for i := range groups {
			if s.Seconds >= minAutoSeconds && percent(similarity(groups[i][0].Embedding, s.Embedding)) >= AutoPercent {
				groups[i] = append(groups[i], s)
				joined = true
				break
			}
		}
		if !joined {
			groups = append(groups, []models.VoiceSample{s})
		}
	}
	return groups
}
