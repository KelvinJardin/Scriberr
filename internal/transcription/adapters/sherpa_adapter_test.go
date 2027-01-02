package adapters

import (
	"math"
	"strings"
	"testing"

	"scriberr/internal/transcription/interfaces"

	"github.com/stretchr/testify/require"
)

func TestHeardPieceWords(t *testing.T) {
	h := heardPiece{
		Tokens:     []string{" St", "ath", "ology", ".", " It", "'", "s", " ok"},
		Timestamps: []float64{1, 1.2, 1.4, 2.5, 3, 3.1, 3.2, 3.3},
		Durations:  []float64{0.1, 0.1, 0.2, 0.3, 0.1, 0, 0.3, 0},
		LogProbs:   []float64{0, math.Log(0.5), 0, math.Log(0.1), 0, 0, 0, 0},
	}
	words := h.words(10)
	require.Len(t, words, 3)
	require.Equal(t, "Stathology.", words[0].Word)
	require.InDelta(t, 0.5, words[0].Score, 0.001, "the sign says nothing about the word")
	require.InDelta(t, 11, words[0].Start, 0.001)
	require.InDelta(t, 11.6, words[0].End, 0.001)
	require.Equal(t, "It's", words[1].Word)
	require.LessOrEqual(t, words[1].End, words[2].Start, "words do not overlap")
	require.Greater(t, words[2].End, words[2].Start)

	segments := sentences(words)
	require.Len(t, segments, 2)
	require.Equal(t, "Stathology.", segments[0].Text)
	require.Equal(t, "It's ok", segments[1].Text)
	require.Empty(t, sentences(nil))
}

func TestHeardPieceNumbers(t *testing.T) {
	h := heardPiece{Tokens: []string{" t", "est", "ing", " ", "1", "5", "1", ",", " that"}, Timestamps: []float64{1, 1.1, 1.2, 1.3, 1.4, 1.5, 1.6, 1.7, 1.8}}
	require.Equal(t, "testing 151, that", joined(h.words(0)))
}

func TestPutTerms(t *testing.T) {
	said := func(text string) []interfaces.TranscriptWord {
		var words []interfaces.TranscriptWord
		for i, w := range strings.Fields(text) {
			words = append(words, interfaces.TranscriptWord{Word: w, Start: float64(i), End: float64(i) + 0.8, Score: 1})
		}
		return words
	}
	again := func(start float64, text string) []interfaces.TranscriptWord {
		words := said(text)
		for i := range words {
			words[i].Start, words[i].End = start+float64(i)*0.9, start+float64(i)*0.9+0.8
		}
		return words
	}
	terms := []string{"Stathology", "Abu Dhabi"}
	require.Equal(t, "we open Stathology, now", joined(putTerms(said("we open stethology, now"), again(2, "Stathology."), terms)))
	require.Equal(t, "we are in AdWords Dabby. now", joined(putTerms(said("we are in AdWords Dabby. now"), again(3, "Abu Dhabi"), terms)))
	unsure := said("we are in AdWords Dabby. now")
	unsure[3].Score = 0.4
	got := putTerms(unsure, again(3, "Abu Dhabi"), terms)
	require.Equal(t, "we are in Abu Dhabi. now", joined(got))
	require.Less(t, got[3].Start, got[4].Start)
	require.Equal(t, "we go home now", joined(putTerms(said("we go home now"), again(2, "Stathology"), terms)), "nothing that sounds like it")
	require.Equal(t, "we go", joined(putTerms(said("we go"), again(20, "Stathology"), terms)))
	require.Empty(t, putTerms(nil, again(2, "Stathology"), terms))
}

func TestQuietest(t *testing.T) {
	samples := make([]int16, sherpaMaxPiece)
	for i := range samples {
		samples[i] = 1000
	}
	for i := 20 * sherpaRate; i < 21*sherpaRate; i++ {
		samples[i] = 1
	}
	cut := quietest(samples)
	require.Greater(t, cut, 20*sherpaRate)
	require.Less(t, cut, 21*sherpaRate)
	for i := 5 * sherpaRate; i < 21*sherpaRate; i++ { // a quiet part that is too early
		samples[i] = 1000
	}
	cut = quietest(samples)
	require.GreaterOrEqual(t, cut, sherpaMinPiece)
	require.LessOrEqual(t, cut, sherpaMaxPiece)
}
