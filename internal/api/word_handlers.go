package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"scriberr/internal/final"
	"scriberr/internal/models"
	"scriberr/internal/transcription/interfaces"
	"scriberr/internal/words"
	"scriberr/pkg/logger"

	"github.com/gin-gonic/gin"
)

// SetWords turns the dictionary on. Call it before SetupRoutes.
func (h *Handler) SetWords(w *words.Service) {
	h.words = w
}

// finalTranscript is the transcript with the corrected words and with every clip given to the
// person who said it. The stored transcript stays as the model made it.
func (h *Handler) finalTranscript(ctx context.Context, job *models.TranscriptionJob) (any, error) {
	raw := json.RawMessage(*job.Transcript)
	var t interfaces.TranscriptResult
	if err := json.Unmarshal(raw, &t); err != nil || len(t.Segments) == 0 {
		if !json.Valid(raw) {
			return nil, errors.New("the transcript is not valid JSON")
		}
		return raw, nil
	}
	var fixes []final.Fix
	var moves []final.Move
	if h.words != nil {
		var err error
		if fixes, err = h.words.Fixes(ctx, job.ID); err != nil {
			return nil, err
		}
	}
	if h.voices != nil {
		var err error
		if moves, err = h.voices.Moves(ctx, job.ID); err != nil {
			return nil, err
		}
	}
	if len(fixes)+len(moves) == 0 {
		return raw, nil
	}
	final.Build(&t, fixes, moves)
	return &t, nil
}

// AddTermRequest holds a name or term for the dictionary
type AddTermRequest struct {
	Text string `json:"text" binding:"required"`
}

// AnswerWordRequest says what a word has to be
type AnswerWordRequest struct {
	Status models.WordStatus `json:"status" binding:"required"` // right, fixed or ignored
	Text   string            `json:"text"`                      // for fixed: the right word
}

// GetWords lists the dictionary
// @Summary List the names and terms
// @Tags words
// @Produce json
// @Success 200 {object} words.Dictionary
// @Security BearerAuth
// @Security ApiKeyAuth
// @Router /api/v1/words [get]
func (h *Handler) GetWords(c *gin.Context) {
	dictionary, err := h.words.Dictionary(c.Request.Context())
	if err != nil {
		h.wordError(c, err)
		return
	}
	c.JSON(http.StatusOK, dictionary)
}

// AddTerm adds a name or term
// @Summary Add a name or term
// @Tags words
// @Accept json
// @Produce json
// @Param request body AddTermRequest true "Name or term"
// @Success 200 {object} words.Dictionary
// @Security BearerAuth
// @Security ApiKeyAuth
// @Router /api/v1/words [post]
func (h *Handler) AddTerm(c *gin.Context) {
	var req AddTermRequest
	if !bindVoiceRequest(c, &req) {
		return
	}
	if err := h.words.Add(c.Request.Context(), req.Text); err != nil {
		h.wordError(c, err)
		return
	}
	h.GetWords(c)
}

// RemoveTerm removes a name or term
// @Summary Remove a name or term
// @Tags words
// @Produce json
// @Param id path int true "Term ID"
// @Success 200 {object} words.Dictionary
// @Security BearerAuth
// @Security ApiKeyAuth
// @Router /api/v1/words/terms/{id} [delete]
func (h *Handler) RemoveTerm(c *gin.Context) {
	id, ok := voiceParam(c)
	if !ok {
		return
	}
	if err := h.words.Remove(c.Request.Context(), id); err != nil {
		h.wordError(c, err)
		return
	}
	h.GetWords(c)
}

// GetWordChecks lists the words that may be wrong
// @Summary List words to check
// @Tags words
// @Produce json
// @Param recording query string false "Only ask about this recording"
// @Success 200 {array} words.Check
// @Security BearerAuth
// @Security ApiKeyAuth
// @Router /api/v1/words/checks [get]
func (h *Handler) GetWordChecks(c *gin.Context) {
	checks, err := h.words.Checks(c.Request.Context(), c.Query("recording"))
	if err != nil {
		h.wordError(c, err)
		return
	}
	c.JSON(http.StatusOK, checks)
}

// AnswerWord says whether a word is right
// @Summary Answer for one word
// @Description Keeps, ignores or corrects a word. An unknown word is settled in every recording.
// @Tags words
// @Accept json
// @Produce json
// @Param id path int true "Check ID"
// @Param request body AnswerWordRequest true "Answer"
// @Success 200 {object} words.Dictionary
// @Security BearerAuth
// @Security ApiKeyAuth
// @Router /api/v1/words/checks/{id} [put]
func (h *Handler) AnswerWord(c *gin.Context) {
	id, ok := voiceParam(c)
	if !ok {
		return
	}
	var req AnswerWordRequest
	if !bindVoiceRequest(c, &req) {
		return
	}
	if err := h.words.Answer(c.Request.Context(), id, req.Status, req.Text); err != nil {
		h.wordError(c, err)
		return
	}
	h.GetWords(c)
}

// UndoWord takes an answer back
// @Summary Undo an answer about a word
// @Tags words
// @Produce json
// @Param id path int true "Check ID"
// @Success 200 {object} words.Dictionary
// @Security BearerAuth
// @Security ApiKeyAuth
// @Router /api/v1/words/checks/{id}/undo [post]
func (h *Handler) UndoWord(c *gin.Context) {
	id, ok := voiceParam(c)
	if !ok {
		return
	}
	if err := h.words.Undo(c.Request.Context(), id); err != nil {
		h.wordError(c, err)
		return
	}
	h.GetWords(c)
}

// GetWordClip plays the sentence around a word
// @Summary Play a word
// @Tags words
// @Produce audio/mpeg
// @Param id path int true "Check ID"
// @Success 200 {file} binary
// @Security BearerAuth
// @Security ApiKeyAuth
// @Router /api/v1/words/clip/{id} [get]
func (h *Handler) GetWordClip(c *gin.Context) {
	id, ok := voiceParam(c)
	if !ok {
		return
	}
	path, start, end, err := h.words.Clip(c.Request.Context(), id)
	if err != nil {
		h.wordError(c, err)
		return
	}
	playPart(c, path, start, end)
}

func (h *Handler) wordError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, words.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	case errors.Is(err, words.ErrBadWord), errors.Is(err, words.ErrBadAnswer):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	default:
		logger.Error("Dictionary request failed", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Something went wrong with the dictionary"})
	}
}
