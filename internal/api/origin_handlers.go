package api

import (
	"net/http"
	"time"

	"scriberr/internal/models"

	"github.com/gin-gonic/gin"
)

// uploadOrigin reads what the sender says about a recording. Empty values were not sent.
func uploadOrigin(c *gin.Context) (device, setting string, recordedAt *time.Time, ok bool) {
	device, setting = c.PostForm("device"), c.PostForm("setting")
	if !validOrigin(c, device, setting) {
		return "", "", nil, false
	}
	if text := c.PostForm("recorded_at"); text != "" {
		at, err := time.Parse(time.RFC3339, text)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "recorded_at must be an RFC 3339 time"})
			return "", "", nil, false
		}
		recordedAt = &at
	}
	return device, setting, recordedAt, true
}

func validOrigin(c *gin.Context, device, setting string) bool {
	if device != "" && !models.IsDevice(device) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Unknown device", "allowed": models.Devices})
		return false
	}
	if setting != "" && !models.IsSetting(setting) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Unknown setting", "allowed": models.Settings})
		return false
	}
	return true
}

// OriginRequest changes where a recording comes from. Empty values stay as they are.
type OriginRequest struct {
	Device  string `json:"device"`
	Setting string `json:"setting"`
}

// UpdateOrigin corrects where a recording comes from
// @Summary Change the device and setting of a recording
// @Tags transcription
// @Accept json
// @Produce json
// @Param id path string true "Job ID"
// @Param request body OriginRequest true "Device and setting"
// @Success 200 {object} OriginRequest
// @Failure 400 {object} map[string]string
// @Failure 404 {object} map[string]string
// @Router /api/v1/transcription/{id}/origin [put]
// @Security ApiKeyAuth
// @Security BearerAuth
func (h *Handler) UpdateOrigin(c *gin.Context) {
	var req OriginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if !validOrigin(c, req.Device, req.Setting) {
		return
	}
	job, err := h.jobRepo.FindByID(c.Request.Context(), c.Param("id"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Job not found"})
		return
	}
	if req.Device != "" {
		job.Device = req.Device
	}
	if req.Setting != "" {
		job.Setting = req.Setting
	}
	if err := h.jobRepo.UpdateOrigin(c.Request.Context(), job.ID, job.Device, job.Setting); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to save"})
		return
	}
	c.JSON(http.StatusOK, OriginRequest{Device: job.Device, Setting: job.Setting})
}
