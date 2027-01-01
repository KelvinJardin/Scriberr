package api

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"strconv"
	"time"

	"scriberr/internal/models"
	"scriberr/internal/voices"
	"scriberr/pkg/logger"

	"github.com/gin-gonic/gin"
)

// SetVoices turns voice learning on. Call it before SetupRoutes.
func (h *Handler) SetVoices(v *voices.Service) {
	h.voices = v
}

// NameVoiceRequest says who a voice is
type NameVoiceRequest struct {
	ID   uint   `json:"id" binding:"required"`
	Name string `json:"name" binding:"required"`
}

// RejectVoiceRequest says that voices are not the suggested person
type RejectVoiceRequest struct {
	IDs      []uint `json:"ids" binding:"required"`
	PersonID uint   `json:"person_id" binding:"required"`
}

// UndoVoiceRequest says which voice to put back
type UndoVoiceRequest struct {
	ID uint `json:"id" binding:"required"`
}

// FindPersonResult is the new state with the number of voices that got the name
type FindPersonResult struct {
	*voices.Overview
	Found int `json:"found"`
}

// IgnoreVoiceRequest lists voices to stop asking about
type IgnoreVoiceRequest struct {
	IDs []uint `json:"ids" binding:"required"`
}

// MarkClipRequest says whether a clip is a person
type MarkClipRequest struct {
	Verdict  models.ClipVerdict `json:"verdict"`   // yes, no, or empty to take the answer back
	PersonID uint               `json:"person_id"` // the person the answer is about
	Name     string             `json:"name"`      // for yes: a name instead of person_id
}

// RenamePersonRequest holds the new name of a person
type RenamePersonRequest struct {
	Name string `json:"name" binding:"required"`
}

// GetVoices lists the voices that need a name and the known people
// @Summary List voices
// @Description Lists voices that need a name, with a suggestion when one is likely, and the known people
// @Tags voices
// @Produce json
// @Success 200 {object} voices.Overview
// @Security BearerAuth
// @Security ApiKeyAuth
// @Router /api/v1/voices [get]
func (h *Handler) GetVoices(c *gin.Context) {
	overview, err := h.voices.Overview(c.Request.Context())
	if err != nil {
		logger.Error("Failed to list voices", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to list voices"})
		return
	}
	c.JSON(http.StatusOK, overview)
}

// NameVoice says who a voice is and trains that person
// @Summary Name a voice
// @Tags voices
// @Accept json
// @Produce json
// @Param request body NameVoiceRequest true "Voice and name"
// @Success 200 {object} voices.Overview
// @Security BearerAuth
// @Security ApiKeyAuth
// @Router /api/v1/voices/name [post]
func (h *Handler) NameVoice(c *gin.Context) {
	var req NameVoiceRequest
	if !bindVoiceRequest(c, &req) {
		return
	}
	h.voiceResult(c, h.voices.Name(c.Request.Context(), req.ID, req.Name))
}

// RejectVoice says that voices are not the suggested person
// @Summary Reject a suggested person
// @Tags voices
// @Accept json
// @Produce json
// @Param request body RejectVoiceRequest true "Voices and person"
// @Success 200 {object} voices.Overview
// @Security BearerAuth
// @Security ApiKeyAuth
// @Router /api/v1/voices/reject [post]
func (h *Handler) RejectVoice(c *gin.Context) {
	var req RejectVoiceRequest
	if !bindVoiceRequest(c, &req) {
		return
	}
	h.voiceResult(c, h.voices.Reject(c.Request.Context(), req.IDs, req.PersonID))
}

// UndoVoice takes back the last answer about a whole voice
// @Summary Undo naming or rejecting a voice
// @Tags voices
// @Accept json
// @Produce json
// @Param request body UndoVoiceRequest true "Voice"
// @Success 200 {object} voices.Overview
// @Security BearerAuth
// @Security ApiKeyAuth
// @Router /api/v1/voices/undo [post]
func (h *Handler) UndoVoice(c *gin.Context) {
	var req UndoVoiceRequest
	if !bindVoiceRequest(c, &req) {
		return
	}
	h.voiceResult(c, h.voices.Undo(c.Request.Context(), req.ID))
}

// FindPerson looks for a person in every voice the user did not name
// @Summary Find a person in more recordings
// @Description Looks again at every voice without a name, also at voices that were rejected as this person
// @Tags voices
// @Produce json
// @Param id path int true "Person ID"
// @Success 200 {object} FindPersonResult
// @Security BearerAuth
// @Security ApiKeyAuth
// @Router /api/v1/voices/people/{id}/find [post]
func (h *Handler) FindPerson(c *gin.Context) {
	id, ok := voiceParam(c)
	if !ok {
		return
	}
	found, err := h.voices.Find(c.Request.Context(), id)
	if err != nil {
		h.voiceResult(c, err)
		return
	}
	overview, err := h.voices.Overview(c.Request.Context())
	if err != nil {
		h.voiceResult(c, err)
		return
	}
	c.JSON(http.StatusOK, FindPersonResult{Overview: overview, Found: found})
}

// GetVoiceChecks lists everything that is not certain, for all people
// @Summary List voices and clips to check
// @Tags voices
// @Produce json
// @Success 200 {array} voices.Check
// @Security BearerAuth
// @Security ApiKeyAuth
// @Router /api/v1/voices/checks [get]
func (h *Handler) GetVoiceChecks(c *gin.Context) {
	checks, err := h.voices.Checks(c.Request.Context())
	if err != nil {
		h.voiceResult(c, err)
		return
	}
	c.JSON(http.StatusOK, checks)
}

// IgnoreVoice stops asking about voices
// @Summary Ignore voices
// @Tags voices
// @Accept json
// @Produce json
// @Param request body IgnoreVoiceRequest true "Voices"
// @Success 200 {object} voices.Overview
// @Security BearerAuth
// @Security ApiKeyAuth
// @Router /api/v1/voices/ignore [post]
func (h *Handler) IgnoreVoice(c *gin.Context) {
	var req IgnoreVoiceRequest
	if !bindVoiceRequest(c, &req) {
		return
	}
	h.voiceResult(c, h.voices.Ignore(c.Request.Context(), req.IDs))
}

// RenamePerson renames a person in every recording
// @Summary Rename a person
// @Description Renames a person in every recording. The name of another person merges the two.
// @Tags voices
// @Accept json
// @Produce json
// @Param id path int true "Person ID"
// @Param request body RenamePersonRequest true "New name"
// @Success 200 {object} voices.Overview
// @Security BearerAuth
// @Security ApiKeyAuth
// @Router /api/v1/voices/people/{id} [put]
func (h *Handler) RenamePerson(c *gin.Context) {
	id, ok := voiceParam(c)
	if !ok {
		return
	}
	var req RenamePersonRequest
	if !bindVoiceRequest(c, &req) {
		return
	}
	h.voiceResult(c, h.voices.RenamePerson(c.Request.Context(), id, req.Name))
}

// ForgetPerson removes a person's voice; names in recordings stay
// @Summary Forget a person's voice
// @Tags voices
// @Produce json
// @Param id path int true "Person ID"
// @Success 200 {object} voices.Overview
// @Security BearerAuth
// @Security ApiKeyAuth
// @Router /api/v1/voices/people/{id} [delete]
func (h *Handler) ForgetPerson(c *gin.Context) {
	id, ok := voiceParam(c)
	if !ok {
		return
	}
	h.voiceResult(c, h.voices.ForgetPerson(c.Request.Context(), id))
}

// GetPerson lists all clips of a person
// @Summary List the clips of a person
// @Tags voices
// @Produce json
// @Param id path int true "Person ID"
// @Success 200 {object} voices.PersonDetail
// @Security BearerAuth
// @Security ApiKeyAuth
// @Router /api/v1/voices/people/{id} [get]
func (h *Handler) GetPerson(c *gin.Context) {
	id, ok := voiceParam(c)
	if !ok {
		return
	}
	person, err := h.voices.Person(c.Request.Context(), id)
	if err != nil {
		h.voiceResult(c, err)
		return
	}
	c.JSON(http.StatusOK, person)
}

// MarkClip says whether a clip is a person
// @Summary Answer for one clip
// @Description Confirms a clip, removes it from a person, or gives it to another person
// @Tags voices
// @Accept json
// @Produce json
// @Param id path int true "Clip ID"
// @Param request body MarkClipRequest true "Answer"
// @Success 200 {object} voices.Overview
// @Security BearerAuth
// @Security ApiKeyAuth
// @Router /api/v1/voices/clip/{id} [put]
func (h *Handler) MarkClip(c *gin.Context) {
	id, ok := voiceParam(c)
	if !ok {
		return
	}
	var req MarkClipRequest
	if !bindVoiceRequest(c, &req) {
		return
	}
	h.voiceResult(c, h.voices.MarkClip(c.Request.Context(), id, req.Verdict, req.PersonID, req.Name))
}

// GetVoiceClip plays a few seconds of a voice
// @Summary Play a voice
// @Tags voices
// @Produce audio/mpeg
// @Param id path int true "Clip ID"
// @Success 200 {file} binary
// @Security BearerAuth
// @Security ApiKeyAuth
// @Router /api/v1/voices/clip/{id} [get]
func (h *Handler) GetVoiceClip(c *gin.Context) {
	id, ok := voiceParam(c)
	if !ok {
		return
	}
	path, start, end, err := h.voices.Clip(c.Request.Context(), id)
	if err != nil {
		h.voiceResult(c, err)
		return
	}
	clip, err := exec.CommandContext(c.Request.Context(), "ffmpeg", "-nostdin", "-v", "error",
		"-ss", fmt.Sprintf("%.2f", start), "-t", fmt.Sprintf("%.2f", end-start), "-i", path,
		"-vn", "-ac", "1", "-b:a", "64k", "-f", "mp3", "-").Output()
	if err != nil {
		logger.Error("Failed to cut voice clip", "clip_id", id, "error", err)
		c.JSON(http.StatusNotFound, gin.H{"error": "The audio of this recording cannot be played"})
		return
	}
	c.Header("Content-Type", "audio/mpeg")
	c.Header("Cache-Control", "private, max-age=3600")
	http.ServeContent(c.Writer, c.Request, "voice.mp3", time.Time{}, bytes.NewReader(clip))
}

func bindVoiceRequest(c *gin.Context, req any) bool {
	if err := c.ShouldBindJSON(req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request: " + err.Error()})
		return false
	}
	return true
}

func voiceParam(c *gin.Context) (uint, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid ID"})
		return 0, false
	}
	return uint(id), true
}

// voiceResult answers a change with the new state, because one name can settle many voices.
func (h *Handler) voiceResult(c *gin.Context, err error) {
	switch {
	case err == nil:
		h.GetVoices(c)
	case errors.Is(err, voices.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	case errors.Is(err, voices.ErrBadName), errors.Is(err, voices.ErrBadAnswer):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	default:
		logger.Error("Voice change failed", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to save"})
	}
}
