package database

import (
	"path/filepath"
	"testing"

	"scriberr/internal/models"
)

func TestOldRecordingsGetTheirOrigin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	if err := Initialize(path); err != nil {
		t.Fatal(err)
	}
	title := "voice: g2-20261230-101500"
	job := models.TranscriptionJob{ID: "a", Title: &title, AudioPath: "a.wav", Parameters: models.WhisperXParams{Device: "cuda"}}
	if err := DB.Create(&job).Error; err != nil {
		t.Fatal(err)
	}
	if err := DB.Exec("UPDATE transcription_jobs SET source_device = '', source_setting = '', recorded_at = NULL").Error; err != nil {
		t.Fatal(err)
	}
	if err := Close(); err != nil {
		t.Fatal(err)
	}
	if err := Initialize(path); err != nil {
		t.Fatal(err)
	}
	defer Close()
	var got models.TranscriptionJob
	if err := DB.First(&got, "id = ?", "a").Error; err != nil {
		t.Fatal(err)
	}
	if got.Device != "glasses" || got.Setting != "in-person" || got.RecordedAt == nil {
		t.Errorf("got %q %q %v", got.Device, got.Setting, got.RecordedAt)
	}
	if got.Parameters.Device != "cuda" {
		t.Errorf("the device that transcribes became %q", got.Parameters.Device)
	}
}
