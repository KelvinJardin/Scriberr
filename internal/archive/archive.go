// Package archive makes the sound of old recordings small. They stay playable.
package archive

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"scriberr/internal/models"
	"scriberr/pkg/logger"

	"gorm.io/gorm"
)

const (
	interval = 24 * time.Hour
	bitrate  = "32k"         // Opus: speech stays clear, about 14 MB for an hour
	maxDrift = 0.5           // seconds that the small file may differ
	timeout  = 2 * time.Hour // for one recording
)

// Archiver makes the sound of recordings small when they are older than a number of days.
type Archiver struct {
	db   *gorm.DB
	days int
}

// New creates an archiver.
func New(db *gorm.DB, days int) *Archiver { return &Archiver{db: db, days: days} }

// Run looks for old recordings once a day until ctx ends.
func (a *Archiver) Run(ctx context.Context) {
	for {
		if err := a.Once(ctx); err != nil && ctx.Err() == nil {
			logger.Error("Making old recordings smaller failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}

// Once makes every old recording small. One bad file does not stop the others.
func (a *Archiver) Once(ctx context.Context) error {
	var jobs []models.TranscriptionJob
	if err := a.db.WithContext(ctx).Select("id, audio_path").Order("created_at").
		Where("status = ? AND NOT is_multi_track AND created_at < ?", models.StatusCompleted, time.Now().AddDate(0, 0, -a.days)).
		Where("LOWER(audio_path) LIKE '%.wav' OR LOWER(audio_path) LIKE '%.flac'").Find(&jobs).Error; err != nil {
		return err
	}
	var failed []error
	for _, job := range jobs {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := a.shrink(ctx, job.ID, job.AudioPath); err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", job.ID, err))
		}
	}
	return errors.Join(failed...)
}

func (a *Archiver) shrink(ctx context.Context, jobID, path string) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	before, err := os.Stat(path)
	if err != nil {
		return err
	}
	small := strings.TrimSuffix(path, filepath.Ext(path)) + ".ogg"
	if _, err := os.Stat(small); err == nil {
		// Left by a run that was stopped, unless a recording uses it.
		var used int64
		if err := a.db.WithContext(ctx).Model(&models.TranscriptionJob{}).Where("audio_path = ?", small).Count(&used).Error; err != nil {
			return err
		}
		if used > 0 {
			return fmt.Errorf("%s belongs to another recording", small)
		}
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(small)
		}
	}()
	if out, err := exec.CommandContext(ctx, "nice", "-n", "15", "ffmpeg", "-nostdin", "-v", "error", "-y", "-i", path,
		"-map", "0:a:0", "-ac", "1", "-c:a", "libopus", "-b:a", bitrate, small).CombinedOutput(); err != nil {
		return fmt.Errorf("ffmpeg: %w: %s", err, out)
	}
	was, err := seconds(ctx, path)
	if err != nil {
		return err
	}
	is, err := seconds(ctx, small)
	if err != nil {
		return err
	}
	if math.Abs(was-is) > maxDrift {
		return fmt.Errorf("the small file has %.1f seconds instead of %.1f", is, was)
	}
	after, err := os.Stat(small)
	if err != nil {
		return err
	}
	// Only when nobody started or moved the recording in the meantime. UpdateColumn: the
	// recording itself did not change.
	result := a.db.WithContext(ctx).Model(&models.TranscriptionJob{}).
		Where("id = ? AND audio_path = ? AND status = ?", jobID, path, models.StatusCompleted).UpdateColumn("audio_path", small)
	if result.Error != nil || result.RowsAffected == 0 {
		return result.Error
	}
	keep = true
	logger.Info("Made an old recording smaller", "job_id", jobID, "before_mb", before.Size()>>20, "after_mb", after.Size()>>20)
	return os.Remove(path)
}

// seconds reads how long a sound file is.
func seconds(ctx context.Context, path string) (float64, error) {
	out, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", path).Output()
	if err != nil {
		return 0, fmt.Errorf("ffprobe: %w", err)
	}
	return strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
}
