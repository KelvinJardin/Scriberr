package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"scriberr/internal/models"
)

// formatTranscriptText renders transcript JSON segments into readable lines like
// "[SPEAKER_01] [00:00:17 - 00:00:19] text", applying custom speaker names.
func formatTranscriptText(transcriptJSON string, speakerMap map[string]string) (string, error) {
	var t Transcript
	if err := json.Unmarshal([]byte(transcriptJSON), &t); err != nil {
		return "", fmt.Errorf("failed to parse transcript data: %w", err)
	}

	var sb strings.Builder
	for _, seg := range t.Segments {
		speakerName := seg.Speaker
		if custom, ok := speakerMap[speakerName]; ok {
			speakerName = custom
		}
		fmt.Fprintf(&sb, "[%s] [%s - %s] %s\n",
			speakerName,
			formatTime(seg.Start),
			formatTime(seg.End),
			strings.TrimSpace(seg.Text),
		)
	}
	return sb.String(), nil
}

// speakerMapForJob loads custom speaker names for a job (best effort).
func (h *Handler) speakerMapForJob(ctx context.Context, jobID string) map[string]string {
	speakerMap := make(map[string]string)
	mappings, err := h.speakerMappingRepo.ListByJob(ctx, jobID)
	if err != nil {
		return speakerMap
	}
	for _, m := range mappings {
		speakerMap[m.OriginalSpeaker] = m.CustomName
	}
	return speakerMap
}

// buildChatContext returns the context block (transcript or summaries) that gets
// prepended to the first user message. A non-nil error carries a user-facing message.
func (h *Handler) buildChatContext(ctx context.Context, session *models.ChatSession, contextWindow int) (string, error) {
	if session.Scope == models.ChatScopeGlobal {
		return h.buildGlobalChatContext(ctx, session, contextWindow)
	}
	return h.buildTranscriptionChatContext(ctx, session, contextWindow)
}

func (h *Handler) buildTranscriptionChatContext(ctx context.Context, session *models.ChatSession, contextWindow int) (string, error) {
	tid := session.TranscriptionIDValue()

	var transcript string
	if session.Transcription != nil && session.Transcription.Transcript != nil {
		transcript = *session.Transcription.Transcript
	}
	if transcript == "" && tid != "" {
		if job, err := h.jobRepo.FindByID(ctx, tid); err == nil && job != nil && job.Transcript != nil {
			transcript = *job.Transcript
		}
	}
	if transcript == "" {
		return "", nil
	}

	clean, err := formatTranscriptText(transcript, h.speakerMapForJob(ctx, tid))
	if err != nil {
		return "", errors.New("failed to parse transcript data")
	}

	block := fmt.Sprintf("You are analyzing the following transcript. Use this transcript to answer questions:\n\n---TRANSCRIPT START---\n%s\n---TRANSCRIPT END---\n\n", clean)
	if len(block)/4 > contextWindow-500 {
		return "", fmt.Errorf("transcript is too long for this model's context window (estimated %d tokens, limit %d); use a model with a larger context window", len(block)/4, contextWindow)
	}
	return block, nil
}

func (h *Handler) buildGlobalChatContext(ctx context.Context, session *models.ChatSession, contextWindow int) (string, error) {
	jobs, err := h.jobRepo.FindByStatus(ctx, models.StatusCompleted)
	if err != nil {
		return "", errors.New("failed to load recordings")
	}

	var cutoff time.Time
	if session.TimeRangeHours != nil && *session.TimeRangeHours > 0 {
		cutoff = time.Now().Add(-time.Duration(*session.TimeRangeHours) * time.Hour)
	}

	// Newest first so that, when trimming to fit the context window, we drop the
	// oldest recordings rather than the most recent ones.
	sort.Slice(jobs, func(i, j int) bool { return jobs[i].CreatedAt.After(jobs[j].CreatedAt) })

	budget := contextWindow - 800 // leave room for the question, history and the answer
	var sb strings.Builder
	used, included, skippedForSpace := 0, 0, 0

	for i := range jobs {
		job := jobs[i]
		if !cutoff.IsZero() && job.CreatedAt.Before(cutoff) {
			continue
		}

		var body string
		if session.UseSummary && job.Summary != nil && strings.TrimSpace(*job.Summary) != "" {
			body = strings.TrimSpace(*job.Summary)
		} else if job.Transcript != nil && *job.Transcript != "" {
			text, terr := formatTranscriptText(*job.Transcript, h.speakerMapForJob(ctx, job.ID))
			if terr != nil {
				continue
			}
			body = text
		} else {
			continue
		}

		title := "Untitled recording"
		if job.Title != nil && strings.TrimSpace(*job.Title) != "" {
			title = strings.TrimSpace(*job.Title)
		}
		entry := fmt.Sprintf("=== %s (%s) ===\n%s\n\n", title, job.CreatedAt.Format("2006-01-02 15:04"), body)

		entryTokens := len(entry) / 4
		if used+entryTokens > budget {
			if included == 0 {
				return "", errors.New("the most recent recording alone exceeds this model's context window; try a model with a larger context window or enable \"Use AI summary\"")
			}
			skippedForSpace++
			continue
		}
		sb.WriteString(entry)
		used += entryTokens
		included++
	}

	if included == 0 {
		return "", errors.New("no completed recordings found in the selected time range")
	}

	source := "transcripts"
	if session.UseSummary {
		source = "AI summaries (falling back to transcripts where no summary exists)"
	}
	header := fmt.Sprintf("You are analyzing %d recording %s. Each recording is delimited by a \"=== Title (date) ===\" header. Use them to answer the user's questions and cite recordings by title when relevant.", included, source)
	if skippedForSpace > 0 {
		header += fmt.Sprintf(" (%d older recording(s) were omitted to fit the context window.)", skippedForSpace)
	}
	return header + "\n\n" + sb.String() + "\n", nil
}
