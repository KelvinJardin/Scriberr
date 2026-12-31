package database

import (
	"path/filepath"
	"testing"

	"scriberr/internal/models"

	"github.com/stretchr/testify/require"
)

func TestOldVoiceColumnsAreRemoved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	require.NoError(t, Initialize(path))
	require.NoError(t, DB.Create(&models.VoiceSample{TranscriptionJobID: "a", Speaker: "S", Embedding: []float32{1}, Status: models.VoicePending}).Error)
	require.NoError(t, DB.Exec("ALTER TABLE voice_samples ADD COLUMN clip_start real NOT NULL DEFAULT 1").Error)
	require.NoError(t, Close())

	require.NoError(t, Initialize(path))
	defer func() { _ = Close() }()
	require.False(t, DB.Migrator().HasColumn("voice_samples", "clip_start"))
	var voices []models.VoiceSample
	require.NoError(t, DB.Find(&voices).Error)
	require.Len(t, voices, 1)
}
