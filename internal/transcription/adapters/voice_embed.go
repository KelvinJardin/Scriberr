package adapters

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// VoiceRequest asks for a voiceprint of every speaker in one recording.
type VoiceRequest struct {
	Audio    string                  `json:"audio"`
	Speakers map[string][][2]float64 `json:"speakers"` // label -> speaking turns in seconds
}

// VoicePrint describes how one speaker sounds.
type VoicePrint struct {
	Embedding []float32 `json:"embedding"`
	Seconds   float64   `json:"seconds"`
	ClipStart float64   `json:"clip_start"`
	ClipEnd   float64   `json:"clip_end"`
}

// VoiceResult holds the voiceprints of one recording.
type VoiceResult struct {
	Speakers map[string]VoicePrint `json:"speakers"`
	Error    string                `json:"error"`
}

// VoiceEmbedder makes voiceprints with the PyAnnote environment.
type VoiceEmbedder struct {
	envPath string
}

// NewVoiceEmbedder creates an embedder that uses the PyAnnote environment at envPath.
func NewVoiceEmbedder(envPath string) *VoiceEmbedder {
	return &VoiceEmbedder{envPath: envPath}
}

// Embed returns one result for each request, in the same order.
func (v *VoiceEmbedder) Embed(ctx context.Context, requests []VoiceRequest) ([]VoiceResult, error) {
	script, err := pyannoteScripts.ReadFile("py/pyannote/voice_embed.py")
	if err != nil {
		return nil, fmt.Errorf("failed to read embedded voice_embed.py: %w", err)
	}
	scriptPath := filepath.Join(v.envPath, "voice_embed.py")
	if err := os.WriteFile(scriptPath, script, 0755); err != nil {
		return nil, fmt.Errorf("failed to write voice script: %w", err)
	}

	dir, err := os.MkdirTemp("", "voices-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	requestPath, outputPath := filepath.Join(dir, "request.json"), filepath.Join(dir, "output.json")
	body, err := json.Marshal(map[string]any{"jobs": requests})
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(requestPath, body, 0600); err != nil {
		return nil, err
	}

	// Low priority: transcriptions matter more than learning voices.
	cmd := exec.CommandContext(ctx, "nice", "-n", "15", "uv", "run", "--native-tls", "--project", v.envPath,
		"python", scriptPath, requestPath, "--output", outputPath)
	cmd.Env = append(os.Environ(), "PYTHONUNBUFFERED=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		if len(out) > 2048 {
			out = out[len(out)-2048:]
		}
		return nil, fmt.Errorf("voice embedding failed: %w: %s", err, out)
	}

	body, err = os.ReadFile(outputPath)
	if err != nil {
		return nil, err
	}
	var output struct {
		Jobs []VoiceResult `json:"jobs"`
	}
	if err := json.Unmarshal(body, &output); err != nil {
		return nil, fmt.Errorf("failed to parse voiceprints: %w", err)
	}
	if len(output.Jobs) != len(requests) {
		return nil, fmt.Errorf("got %d voice results for %d recordings", len(output.Jobs), len(requests))
	}
	return output.Jobs, nil
}
