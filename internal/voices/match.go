package voices

import (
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

	// Similarity to percent. Measured on real meetings with the community-1 model:
	// different people stay below 0.60, the same person in two meetings scores 0.70-0.95.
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

// personPrints averages the confirmed voiceprints of each person.
func personPrints(samples []models.VoiceSample) map[uint][]float32 {
	sums := map[uint][]float64{}
	for _, s := range samples {
		if s.Status != models.VoiceConfirmed || s.PersonID == nil {
			continue
		}
		sum := sums[*s.PersonID]
		if sum == nil {
			sum = make([]float64, len(s.Embedding))
			sums[*s.PersonID] = sum
		}
		if len(sum) != len(s.Embedding) {
			continue
		}
		weight := min(s.Seconds, 60) // one long meeting must not drown out the others
		for i, x := range s.Embedding {
			sum[i] += float64(x) * weight
		}
	}
	prints := map[uint][]float32{}
	for id, sum := range sums {
		var norm float64
		for _, x := range sum {
			norm += x * x
		}
		if norm == 0 {
			continue
		}
		print := make([]float32, len(sum))
		for i, x := range sum {
			print[i] = float32(x / math.Sqrt(norm))
		}
		prints[id] = print
	}
	return prints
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
