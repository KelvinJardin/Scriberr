package api

import (
	"context"
	"log"
	"strings"
	"time"

	"scriberr/internal/llm"
	"scriberr/internal/models"

	"gorm.io/gorm"
)

const defaultAutoSummaryPrompt = `Summarize this recording. Provide a concise overview of the main topics discussed, key points, decisions made, and any action items. Use clear markdown formatting with headings and bullet points.`

// RunAutoSummary generates and persists a summary for a freshly completed job,
// but only when auto-summarization is enabled in summary settings. Safe to call
// in a goroutine; all failures are logged and swallowed.
func (h *Handler) RunAutoSummary(jobID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	setting, err := h.summaryRepo.GetSettings(ctx)
	if err != nil || setting == nil || !setting.AutoSummarize {
		return
	}

	job, err := h.jobRepo.FindByID(ctx, jobID)
	if err != nil || job == nil || job.Status != models.StatusCompleted {
		return
	}
	if job.Transcript == nil || strings.TrimSpace(*job.Transcript) == "" {
		return
	}

	// Don't clobber an existing summary.
	if existing, err := h.summaryRepo.GetLatestSummary(ctx, jobID); err == nil && existing != nil && strings.TrimSpace(existing.Content) != "" {
		return
	}

	model := setting.DefaultModel
	prompt := defaultAutoSummaryPrompt
	var templateID *string
	if setting.DefaultTemplateID != nil && *setting.DefaultTemplateID != "" {
		if tmpl, terr := h.summaryRepo.FindByID(ctx, *setting.DefaultTemplateID); terr == nil && tmpl != nil {
			if strings.TrimSpace(tmpl.Prompt) != "" {
				prompt = tmpl.Prompt
			}
			if strings.TrimSpace(tmpl.Model) != "" {
				model = tmpl.Model
			}
			id := tmpl.ID
			templateID = &id
		} else if terr != nil && terr != gorm.ErrRecordNotFound {
			log.Printf("[auto-summary] failed to load template %s: %v", *setting.DefaultTemplateID, terr)
		}
	}

	if strings.TrimSpace(model) == "" {
		log.Printf("[auto-summary] skipped job=%s: no default model configured", jobID)
		return
	}

	svc, _, err := h.getLLMService(ctx)
	if err != nil {
		log.Printf("[auto-summary] skipped job=%s: %v", jobID, err)
		return
	}

	transcriptText, err := formatTranscriptText(*job.Transcript, h.speakerMapForJob(ctx, jobID))
	if err != nil {
		log.Printf("[auto-summary] skipped job=%s: %v", jobID, err)
		return
	}

	content := "Transcript (with speaker labels - each line is prefixed with [SPEAKER_NAME]):\n" +
		transcriptText + "\n\nInstructions:\n" + prompt

	start := time.Now()
	resp, err := svc.ChatCompletion(ctx, model, []llm.ChatMessage{{Role: "user", Content: content}}, 0.0)
	if err != nil || resp == nil || len(resp.Choices) == 0 {
		log.Printf("[auto-summary] failed job=%s model=%s err=%v", jobID, model, err)
		return
	}
	text := strings.TrimSpace(resp.Choices[0].Message.Content)
	if text == "" {
		return
	}

	summary := &models.Summary{
		TranscriptionID: jobID,
		TemplateID:      templateID,
		Model:           model,
		Content:         text,
	}
	if err := h.summaryRepo.SaveSummary(ctx, summary); err != nil {
		log.Printf("[auto-summary] failed to persist summary job=%s: %v", jobID, err)
	}
	_ = h.jobRepo.UpdateSummary(ctx, jobID, text)
	log.Printf("[auto-summary] done job=%s model=%s bytes=%d duration_ms=%d", jobID, model, len(text), time.Since(start).Milliseconds())
}
