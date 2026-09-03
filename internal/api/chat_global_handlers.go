package api

import (
	"net/http"
	"time"

	"scriberr/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// GlobalChatCreateRequest is the body for creating a global (all-recordings) chat session.
type GlobalChatCreateRequest struct {
	Model          string `json:"model" binding:"required"`
	Title          string `json:"title,omitempty"`
	TimeRangeHours *int   `json:"time_range_hours,omitempty"` // omitted => 24h; 0 => all time
	UseSummary     bool   `json:"use_summary,omitempty"`
}

// GlobalChatUpdateRequest tweaks an existing global chat session's filters.
type GlobalChatUpdateRequest struct {
	Title          *string `json:"title,omitempty"`
	TimeRangeHours *int    `json:"time_range_hours,omitempty"`
	UseSummary     *bool   `json:"use_summary,omitempty"`
}

const defaultGlobalChatHours = 24

// @Summary Create a global chat session
// @Description Create a chat session that references all recent recordings
// @Tags chat
// @Accept json
// @Produce json
// @Param request body GlobalChatCreateRequest true "Global chat session request"
// @Success 201 {object} ChatSessionResponse
// @Router /api/v1/chat/global/sessions [post]
// @Security ApiKeyAuth
// @Security BearerAuth
func (h *Handler) CreateGlobalChatSession(c *gin.Context) {
	var req GlobalChatCreateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if _, _, err := h.getLLMService(c.Request.Context()); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	hours := defaultGlobalChatHours
	if req.TimeRangeHours != nil {
		hours = *req.TimeRangeHours
	}
	var timeRange *int
	if hours > 0 {
		timeRange = &hours
	}

	title := req.Title
	if title == "" {
		title = "New Chat Session"
	}

	now := time.Now()
	session := &models.ChatSession{
		Scope:          models.ChatScopeGlobal,
		TimeRangeHours: timeRange,
		UseSummary:     req.UseSummary,
		Title:          title,
		Model:          req.Model,
		Provider:       "openai",
		LastActivityAt: &now,
		IsActive:       true,
	}

	if err := h.chatRepo.Create(c.Request.Context(), session); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create chat session"})
		return
	}

	c.JSON(http.StatusCreated, newChatSessionResponse(session))
}

// @Summary List global chat sessions
// @Tags chat
// @Produce json
// @Success 200 {array} ChatSessionResponse
// @Router /api/v1/chat/global/sessions [get]
// @Security ApiKeyAuth
// @Security BearerAuth
func (h *Handler) GetGlobalChatSessions(c *gin.Context) {
	sessions, err := h.chatRepo.ListGlobal(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get chat sessions"})
		return
	}

	sessionIDs := make([]string, len(sessions))
	for i, s := range sessions {
		sessionIDs[i] = s.ID
	}
	messageCountMap, _ := h.chatRepo.GetMessageCountsBySessionIDs(c.Request.Context(), sessionIDs)
	lastMsgsMap, _ := h.chatRepo.GetLastMessagesBySessionIDs(c.Request.Context(), sessionIDs)

	lastMessageMap := make(map[string]*ChatMessageResponse)
	for id, msg := range lastMsgsMap {
		lastMessageMap[id] = &ChatMessageResponse{ID: msg.ID, Role: msg.Role, Content: msg.Content, CreatedAt: msg.CreatedAt}
	}

	c.JSON(http.StatusOK, buildSessionListResponses(sessions, messageCountMap, lastMessageMap))
}

// @Summary Update a global chat session's filters
// @Tags chat
// @Accept json
// @Produce json
// @Param session_id path string true "Chat Session ID"
// @Param request body GlobalChatUpdateRequest true "Fields to update"
// @Success 200 {object} ChatSessionResponse
// @Router /api/v1/chat/global/sessions/{session_id} [patch]
// @Security ApiKeyAuth
// @Security BearerAuth
func (h *Handler) UpdateGlobalChatSession(c *gin.Context) {
	sessionID := c.Param("session_id")
	var req GlobalChatUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	session, err := h.chatRepo.FindByID(c.Request.Context(), sessionID)
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			c.JSON(http.StatusNotFound, gin.H{"error": "Chat session not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get chat session"})
		return
	}
	if session.Scope != models.ChatScopeGlobal {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Not a global chat session"})
		return
	}

	if req.Title != nil {
		session.Title = *req.Title
	}
	if req.UseSummary != nil {
		session.UseSummary = *req.UseSummary
	}
	if req.TimeRangeHours != nil {
		if *req.TimeRangeHours > 0 {
			hrs := *req.TimeRangeHours
			session.TimeRangeHours = &hrs
		} else {
			session.TimeRangeHours = nil
		}
	}

	if err := h.chatRepo.Update(c.Request.Context(), session); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update chat session"})
		return
	}
	c.JSON(http.StatusOK, newChatSessionResponse(session))
}
