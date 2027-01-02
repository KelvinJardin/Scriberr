package archive

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"scriberr/internal/database"
	"scriberr/internal/models"

	"github.com/stretchr/testify/require"
)

func TestOnlyOldFinishedRecordingsBecomeSmall(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is not installed")
	}
	dir := t.TempDir()
	require.NoError(t, database.Initialize(filepath.Join(dir, "test.db")))
	t.Cleanup(func() { _ = database.Close() })
	add := func(id, ext string, days int, status models.JobStatus) string {
		path := filepath.Join(dir, id+ext)
		require.NoError(t, exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=d=5", path).Run())
		require.NoError(t, database.DB.Create(&models.TranscriptionJob{
			ID: id, Status: status, AudioPath: path, CreatedAt: time.Now().AddDate(0, 0, -days),
		}).Error)
		return path
	}
	old := add("old", ".wav", 31, models.StatusCompleted)
	recent := add("recent", ".wav", 29, models.StatusCompleted)
	failed := add("failed", ".flac", 99, models.StatusFailed)
	small := add("small", ".mp3", 99, models.StatusCompleted)
	bad := filepath.Join(dir, "bad.wav")
	require.NoError(t, os.WriteFile(bad, []byte("no sound"), 0600))
	require.NoError(t, database.DB.Create(&models.TranscriptionJob{
		ID: "bad", Status: models.StatusCompleted, AudioPath: bad, CreatedAt: time.Now().AddDate(0, 0, -50),
	}).Error)

	require.ErrorContains(t, New(database.DB, 30).Once(context.Background()), "bad: ")
	path := func(id string) string {
		var job models.TranscriptionJob
		require.NoError(t, database.DB.First(&job, "id = ?", id).Error)
		require.FileExists(t, job.AudioPath)
		return job.AudioPath
	}
	require.Equal(t, filepath.Join(dir, "old.ogg"), path("old"))
	require.NoFileExists(t, old)
	require.Equal(t, recent, path("recent"))
	require.Equal(t, failed, path("failed"))
	require.Equal(t, small, path("small"))
	require.Equal(t, bad, path("bad"))
	require.NoFileExists(t, filepath.Join(dir, "bad.ogg"))
}
