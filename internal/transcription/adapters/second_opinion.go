package adapters

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

//go:embed py/whisper/*.py
var whisperScripts embed.FS

// SoundPart is a short part of a recording.
type SoundPart struct {
	Audio string  `json:"audio"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

// SecondOpinion hears parts of recordings again with Whisper, in the WhisperX environment.
type SecondOpinion struct {
	envPath string
	model   string
}

// NewSecondOpinion creates a checker that uses the environment at envPath.
func NewSecondOpinion(envPath, model string) *SecondOpinion {
	return &SecondOpinion{envPath: envPath, model: model}
}

// Hear returns what Whisper hears in each part, in the same order.
func (s *SecondOpinion) Hear(ctx context.Context, parts []SoundPart) ([]string, error) {
	script, err := whisperScripts.ReadFile("py/whisper/second_opinion.py")
	if err != nil {
		return nil, fmt.Errorf("failed to read embedded second_opinion.py: %w", err)
	}
	dir, err := os.MkdirTemp("", "words-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	scriptPath, requestPath, outputPath := filepath.Join(dir, "second_opinion.py"), filepath.Join(dir, "request.json"), filepath.Join(dir, "output.json")
	if err := os.WriteFile(scriptPath, script, 0600); err != nil {
		return nil, err
	}
	body, err := json.Marshal(map[string]any{"model": s.model, "parts": parts})
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(requestPath, body, 0600); err != nil {
		return nil, err
	}
	// Low priority: transcriptions matter more.
	cmd := exec.CommandContext(ctx, "nice", "-n", "15", "uv", "run", "--native-tls", "--project", filepath.Join(s.envPath, "WhisperX"),
		"python", scriptPath, requestPath, "--output", outputPath)
	cmd.Env = append(os.Environ(), "PYTHONUNBUFFERED=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		if len(out) > 2048 {
			out = out[len(out)-2048:]
		}
		return nil, fmt.Errorf("second opinion failed: %w: %s", err, out)
	}
	if body, err = os.ReadFile(outputPath); err != nil {
		return nil, err
	}
	var output struct {
		Parts []string `json:"parts"`
	}
	if err := json.Unmarshal(body, &output); err != nil {
		return nil, fmt.Errorf("failed to parse the second opinion: %w", err)
	}
	if len(output.Parts) != len(parts) {
		return nil, fmt.Errorf("got %d answers for %d parts", len(output.Parts), len(parts))
	}
	return output.Parts, nil
}
