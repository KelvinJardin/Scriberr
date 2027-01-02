// Package words keeps the names and terms of the user, and finds words that may be heard wrong.
package words

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"scriberr/internal/final"
	"scriberr/internal/models"
	"scriberr/internal/transcription/adapters"
	"scriberr/internal/transcription/interfaces"
	"scriberr/pkg/logger"

	"gorm.io/gorm"
)

const (
	scanInterval = 30 * time.Second
	hearTimeout  = time.Hour
	maxAttempts  = 3
	context_     = 9 // words shown before and after the word
)

// ErrNotFound means the word does not exist (any more).
var ErrNotFound = errors.New("word not found")

// ErrBadWord means the text is empty or too long.
var ErrBadWord = errors.New("enter 1 to 100 characters")

// ErrBadAnswer means the answer is not one of the possible ones.
var ErrBadAnswer = errors.New("answer right, ignored or fixed")

// Hearer hears parts of recordings again with another model.
type Hearer interface {
	Hear(ctx context.Context, parts []adapters.SoundPart) ([]string, error)
}

// Service keeps the dictionary and the words to check.
type Service struct {
	db      *gorm.DB
	hearer  Hearer
	english map[string]bool
	mu      sync.Mutex // one change at a time
}

// NewService creates a word service. The word lists tell which words are normal English.
func NewService(db *gorm.DB, hearer Hearer, wordLists ...string) *Service {
	s := &Service{db: db, hearer: hearer, english: loadEnglish(wordLists)}
	if s.english == nil {
		logger.Warn("No English word list found: unknown words are not checked", "paths", wordLists)
	}
	return s
}

func (s *Service) known(db *gorm.DB) (vocabulary, []string, error) {
	var terms []models.Term
	var people []string
	if err := db.Order("text COLLATE NOCASE").Find(&terms).Error; err != nil {
		return vocabulary{}, nil, err
	}
	if err := db.Model(&models.Person{}).Order("name COLLATE NOCASE").Pluck("name", &people).Error; err != nil {
		return vocabulary{}, nil, err
	}
	names := slices.Clone(people)
	for _, t := range terms {
		if !t.Ignored {
			names = append(names, t.Text)
		}
	}
	return vocabulary{s.english, ownWords(terms, people)}, names, nil
}

// Listen returns the names and terms that the transcriber has to listen for.
func (s *Service) Listen(ctx context.Context) []string {
	_, names, err := s.known(s.db.WithContext(ctx))
	if err != nil {
		logger.Error("Failed to read the dictionary", "error", err)
	}
	return names
}

// Run looks at the words of every finished recording until ctx ends.
func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(scanInterval)
	defer ticker.Stop()
	for {
		for {
			more, err := s.ScanNext(ctx)
			if err != nil && ctx.Err() == nil {
				logger.Error("Checking words failed", "error", err)
			}
			if !more || err != nil {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// ScanNext looks at the words of the next recording. It reports whether there was one.
func (s *Service) ScanNext(ctx context.Context) (bool, error) {
	db := s.db.WithContext(ctx)
	var waiting []struct {
		ID          string
		ExecutionID string
		Attempts    int
		TriedAt     *time.Time
	}
	if err := db.Raw(`
		SELECT latest.id, latest.execution_id,
			CASE WHEN w.execution_id = latest.execution_id THEN w.attempts ELSE 0 END AS attempts, w.updated_at AS tried_at
		FROM (
			SELECT j.id, j.created_at, COALESCE((
				SELECT e.id FROM transcription_job_executions e
				WHERE e.transcription_job_id = j.id AND e.status = ?
				ORDER BY e.started_at DESC LIMIT 1), '') AS execution_id
			FROM transcription_jobs j
			WHERE j.status = ? AND j.deleted_at IS NULL AND NOT j.is_multi_track AND j.transcript IS NOT NULL
		) latest LEFT JOIN word_scans w ON w.transcription_job_id = latest.id
		WHERE w.transcription_job_id IS NULL OR w.execution_id <> latest.execution_id OR NOT w.done
		ORDER BY latest.created_at DESC`, models.StatusCompleted, models.StatusCompleted).Scan(&waiting).Error; err != nil {
		return false, err
	}
	for _, job := range waiting {
		if job.Attempts > 0 && job.TriedAt != nil && time.Since(*job.TriedAt) < time.Duration(job.Attempts*job.Attempts)*5*time.Minute {
			continue
		}
		scan := models.WordScan{TranscriptionJobID: job.ID, ExecutionID: job.ExecutionID, Done: true, Attempts: job.Attempts + 1}
		checks, err := s.scan(ctx, job.ID, scan.Attempts >= maxAttempts)
		if err != nil {
			if ctx.Err() != nil {
				return false, ctx.Err() // shutting down is not a failure of the recording
			}
			scan.Done, scan.Error = false, err.Error()
			if saveErr := db.Save(&scan).Error; saveErr != nil {
				return false, saveErr
			}
			return true, err
		}
		return true, s.save(ctx, scan, checks)
	}
	return false, nil
}

// scan finds the words of one recording to ask about. Without the second model there is less to choose from.
func (s *Service) scan(ctx context.Context, jobID string, alone bool) ([]models.WordCheck, error) {
	db := s.db.WithContext(ctx)
	var job models.TranscriptionJob
	if err := db.Select("id, audio_path, transcript").First(&job, "id = ?", jobID).Error; err != nil {
		return nil, err
	}
	var t interfaces.TranscriptResult
	if job.Transcript == nil || json.Unmarshal([]byte(*job.Transcript), &t) != nil {
		return nil, nil
	}
	known, names, err := s.known(db)
	if err != nil {
		return nil, err
	}
	words := slices.Concat(final.Words(&t)...)
	found := find(words, known, strings.Contains(strings.ToLower(t.ModelUsed), "parakeet"))
	if len(found) == 0 {
		return nil, nil
	}

	heard := make([]string, len(found))
	if !alone {
		parts := make([]adapters.SoundPart, len(found))
		for i, c := range found {
			parts[i] = adapters.SoundPart{Audio: job.AudioPath, Start: max(0, words[c.at].Start-around), End: words[c.at].End + around}
		}
		hearCtx, cancel := context.WithTimeout(ctx, hearTimeout)
		defer cancel()
		if heard, err = s.hearer.Hear(hearCtx, parts); err != nil {
			return nil, err
		}
	}

	// The same mistake was corrected before.
	var fixed []models.WordCheck
	if err := db.Where("status = ? AND unknown", models.WordFixed).Order("updated_at").Find(&fixed).Error; err != nil {
		return nil, err
	}
	answers := map[string]string{}
	for _, c := range fixed {
		answers[c.Key] = c.Answer
	}

	var checks []models.WordCheck
	asked := 0
	for i, c := range found {
		near := func(limit float64) (from, to int) {
			from, to = c.at, c.at+1
			for from > 0 && words[c.at].Start-words[from-1].Start < limit {
				from--
			}
			for to < len(words) && words[to].End-words[c.at].End < limit {
				to++
			}
			return from, to
		}
		left, right := near(around - 0.5)
		said := make([]string, 0, right-left)
		for _, w := range words[left:right] {
			said = append(said, w.Word)
		}
		from, to, other, same := compare(said, c.at-left, strings.Fields(heard[i]), c.unknown)
		from, to = from+left, to+left
		check := models.WordCheck{
			TranscriptionJobID: jobID, Count: c.count, Unknown: c.unknown, Score: c.score, Status: models.WordOpen,
		}
		if answer, ok := answers[c.key]; ok && c.unknown {
			check.Status, check.Answer = models.WordAuto, answer
			from, to = c.at, c.at+1
		} else {
			// Only what both models hear differently, or a word that nobody knows, is a question.
			if !c.unknown && (same || !matters(joinWords(words[from:to]), other)) {
				continue
			}
			if asked == maxAsk {
				continue
			}
			asked++
			if to-from > 1 { // the second model hears other words here: the question is about all of them
				check.Unknown, check.Count = false, 1
			}
			if other != "" {
				check.Options = append(check.Options, other)
			}
			check.Options = append(check.Options, similar([]string{joinWords(words[from:to]), other}, names)...)
			check.Options = distinct(check.Options, joinWords(words[from:to]))
		}
		check.Heard = joinWords(words[from:to])
		check.Key = final.Key(check.Heard)
		check.Start, check.End = words[from].Start, words[to-1].End
		check.Before = sentence(words[max(0, from-context_):from])
		check.After = sentence(words[to:min(len(words), to+context_)])
		checks = append(checks, check)
	}
	return checks, nil
}

func sentence(words []interfaces.TranscriptWord) string {
	all := make([]string, len(words))
	for i, w := range words {
		all[i] = w.Word
	}
	return strings.Join(all, " ")
}

// joinWords is the words without the signs around them.
func joinWords(words []interfaces.TranscriptWord) string {
	text := sentence(words)
	if len(words) == 1 {
		return bare(text)
	}
	return strings.TrimFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// distinct removes the options that are the same, or the same as what was heard.
func distinct(options []string, heard string) []string {
	seen, list := map[string]bool{final.Key(heard): true}, []string{}
	for _, o := range options {
		if key := final.Key(o); key != "" && !seen[key] {
			seen[key] = true
			list = append(list, o)
		}
	}
	return list[:min(3, len(list))]
}

// save stores the questions of a recording. Answers that the user gave stay.
func (s *Service) save(ctx context.Context, scan models.WordScan, checks []models.WordCheck) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Delete(&models.WordCheck{}, "transcription_job_id = ? AND status IN ?", scan.TranscriptionJobID,
			[]models.WordStatus{models.WordOpen, models.WordAuto}).Error; err != nil {
			return err
		}
		var settled []models.WordCheck
		if err := tx.Find(&settled, "transcription_job_id = ?", scan.TranscriptionJobID).Error; err != nil {
			return err
		}
		known, _, err := s.known(tx) // the user can have answered during the scan
		if err != nil {
			return err
		}
		for _, c := range checks {
			if c.Unknown && c.Status == models.WordOpen && known.has(c.Key) {
				continue
			}
			if slices.ContainsFunc(settled, func(old models.WordCheck) bool {
				return old.Key == c.Key && (c.Unknown || old.Start < c.End && old.End > c.Start)
			}) {
				continue
			}
			if slices.ContainsFunc(checks, func(o models.WordCheck) bool { // two candidates in the same words
				return o.Start < c.End && o.End > c.Start && o.ID != 0
			}) {
				continue
			}
			if err := tx.Create(&c).Error; err != nil {
				return err
			}
			for i := range checks {
				if checks[i].Start == c.Start && checks[i].End == c.End {
					checks[i].ID = c.ID
				}
			}
		}
		logger.Info("Words checked", "job_id", scan.TranscriptionJobID, "questions", len(checks))
		return tx.Save(&scan).Error
	})
}

// Check is one question: is this word right?
type Check struct {
	ID         uint      `json:"id"`
	Heard      string    `json:"heard"`
	Before     string    `json:"before"`
	After      string    `json:"after"`
	Options    []string  `json:"options"`
	Unknown    bool      `json:"unknown"` // the answer teaches Scriberr a word
	Count      int       `json:"count"`   // how often it is in the recordings
	Recordings int       `json:"recordings"`
	JobID      string    `json:"job_id"`
	Title      string    `json:"title"`
	Date       time.Time `json:"date"`
}

// Checks lists the words to check, in all recordings or in one. A word is asked once.
func (s *Service) Checks(ctx context.Context, jobID string) ([]Check, error) {
	var rows []struct {
		models.WordCheck
		Title string
		Date  time.Time
	}
	if err := s.db.WithContext(ctx).Table("word_checks").
		Select("word_checks.*, COALESCE(NULLIF(j.title, ''), 'Untitled recording') AS title, j.created_at AS date").
		Joins("JOIN transcription_jobs j ON j.id = word_checks.transcription_job_id AND j.deleted_at IS NULL").
		Where("word_checks.status = ?", models.WordOpen).Order("j.created_at DESC, word_checks.id").Scan(&rows).Error; err != nil {
		return nil, err
	}
	list, at, here := []Check{}, map[string]int{}, map[string]bool{}
	for _, r := range rows {
		if i, ok := at[r.Key]; ok && r.Unknown {
			list[i].Count += r.Count
			list[i].Recordings++
			if r.TranscriptionJobID == jobID { // show it as it is said in this recording
				c := &list[i]
				c.ID, c.Heard, c.Before, c.After, c.Options = r.ID, r.Heard, r.Before, r.After, r.Options
				c.JobID, c.Title, c.Date = r.TranscriptionJobID, r.Title, r.Date
				here[r.Key] = true
			}
			continue
		}
		if jobID != "" && !r.Unknown && r.TranscriptionJobID != jobID {
			continue
		}
		if r.Unknown {
			at[r.Key] = len(list)
			here[r.Key] = r.TranscriptionJobID == jobID
		}
		options := r.Options
		if options == nil {
			options = []string{}
		}
		list = append(list, Check{
			ID: r.ID, Heard: r.Heard, Before: r.Before, After: r.After, Options: options, Unknown: r.Unknown,
			Count: r.Count, Recordings: 1, JobID: r.TranscriptionJobID, Title: r.Title, Date: r.Date,
		})
	}
	if jobID != "" {
		list = slices.DeleteFunc(list, func(c Check) bool { return c.Unknown && !here[final.Key(c.Heard)] })
	}
	return list, nil
}

// Answer stores what the user says about a word. The same unknown word is settled everywhere.
func (s *Service) Answer(ctx context.Context, id uint, status models.WordStatus, text string) error {
	return s.change(ctx, func(tx *gorm.DB) error {
		var check models.WordCheck
		if err := first(tx, &check, id); err != nil {
			return err
		}
		if check.Status != models.WordOpen {
			if err := undo(tx, id); err != nil {
				return err
			}
			if err := first(tx, &check, id); err != nil {
				return err
			}
		}
		known, _, err := s.known(tx)
		if err != nil {
			return err
		}
		var term *models.Term
		switch status {
		case models.WordRight, models.WordIgnored:
			text = ""
			if check.Unknown {
				term = &models.Term{Text: check.Heard, Ignored: status == models.WordIgnored}
			}
		case models.WordFixed:
			if text, err = clean(text); err != nil {
				return err
			}
			if text == check.Heard {
				return s.answerRight(tx, &check)
			}
			if slices.ContainsFunc(strings.Fields(final.Key(text)), func(w string) bool { return !known.has(w) }) {
				term = &models.Term{Text: text}
			}
		default:
			return ErrBadAnswer
		}
		return settle(tx, &check, status, text, term)
	})
}

func (s *Service) answerRight(tx *gorm.DB, check *models.WordCheck) error {
	var term *models.Term
	if check.Unknown {
		term = &models.Term{Text: check.Heard}
	}
	return settle(tx, check, models.WordRight, "", term)
}

func settle(tx *gorm.DB, check *models.WordCheck, status models.WordStatus, answer string, term *models.Term) error {
	var termID *uint
	if term != nil {
		added, err := addTerm(tx, term)
		if err != nil {
			return err
		}
		if added {
			termID = &term.ID
			// Other questions about the new word need no answer any more.
			if err := tx.Model(&models.WordCheck{}).Where("status = ? AND unknown AND key = ? AND key <> ?", models.WordOpen, term.Key, check.Key).
				Updates(map[string]any{"status": models.WordRight, "group_id": check.ID}).Error; err != nil {
				return err
			}
		}
	}
	same := tx.Model(&models.WordCheck{}).Where("id = ?", check.ID)
	if check.Unknown {
		same = tx.Model(&models.WordCheck{}).Where("id = ? OR (status = ? AND unknown AND key = ?)", check.ID, models.WordOpen, check.Key)
	}
	if err := same.Updates(map[string]any{"status": status, "answer": answer, "group_id": check.ID}).Error; err != nil {
		return err
	}
	return tx.Model(&models.WordCheck{}).Where("id = ?", check.ID).Update("term_id", termID).Error
}

// addTerm adds a term, unless it is there already. It reports whether it did.
func addTerm(tx *gorm.DB, term *models.Term) (bool, error) {
	term.Key = final.Key(term.Text)
	var old models.Term
	if err := tx.Limit(1).Find(&old, "key = ?", term.Key).Error; err != nil {
		return false, err
	}
	if old.ID == 0 {
		return true, tx.Create(term).Error
	}
	*term = old
	return false, nil
}

// Undo takes an answer back, also where it settled the same word in other recordings.
func (s *Service) Undo(ctx context.Context, id uint) error {
	return s.change(ctx, func(tx *gorm.DB) error {
		var check models.WordCheck
		if err := first(tx, &check, id); err != nil {
			return err
		}
		return undo(tx, id)
	})
}

func undo(tx *gorm.DB, id uint) error {
	var check models.WordCheck
	if err := first(tx, &check, id); err != nil {
		return err
	}
	if check.TermID != nil {
		if err := tx.Delete(&models.Term{}, *check.TermID).Error; err != nil {
			return err
		}
	}
	return tx.Model(&models.WordCheck{}).Where("id = ? OR group_id = ?", id, id).
		Updates(map[string]any{"status": models.WordOpen, "answer": "", "term_id": nil, "group_id": nil}).Error
}

// Dictionary is every word that the user taught Scriberr.
type Dictionary struct {
	Terms  []models.Term `json:"terms"`
	People []string      `json:"people"` // the names of known voices count too
	Open   int           `json:"open"`   // questions that wait
}

// Dictionary lists the terms and the names.
func (s *Service) Dictionary(ctx context.Context) (*Dictionary, error) {
	d := &Dictionary{Terms: []models.Term{}, People: []string{}}
	db := s.db.WithContext(ctx)
	if err := db.Order("text COLLATE NOCASE").Find(&d.Terms).Error; err != nil {
		return nil, err
	}
	if err := db.Model(&models.Person{}).Order("name COLLATE NOCASE").Pluck("name", &d.People).Error; err != nil {
		return nil, err
	}
	checks, err := s.Checks(ctx, "")
	d.Open = len(checks)
	return d, err
}

// Add puts a name or term in the dictionary. An ignored word becomes a term.
func (s *Service) Add(ctx context.Context, text string) error {
	text, err := clean(text)
	if err != nil {
		return err
	}
	return s.change(ctx, func(tx *gorm.DB) error {
		term := &models.Term{Text: text}
		added, err := addTerm(tx, term)
		if err != nil {
			return err
		}
		if !added {
			if err := tx.Model(term).Updates(map[string]any{"text": text, "ignored": false}).Error; err != nil {
				return err
			}
		}
		return tx.Model(&models.WordCheck{}).Where("status = ? AND unknown AND key = ?", models.WordOpen, term.Key).
			Update("status", models.WordRight).Error
	})
}

// Remove takes a term out of the dictionary. Corrected transcripts stay corrected.
func (s *Service) Remove(ctx context.Context, id uint) error {
	return s.change(ctx, func(tx *gorm.DB) error {
		result := tx.Delete(&models.Term{}, id)
		if result.Error == nil && result.RowsAffected == 0 {
			return ErrNotFound
		}
		return result.Error
	})
}

// Fixes returns the corrected words of a recording.
func (s *Service) Fixes(ctx context.Context, jobID string) ([]final.Fix, error) {
	var checks []models.WordCheck
	if err := s.db.WithContext(ctx).Order("start").Find(&checks, "transcription_job_id = ? AND status IN ?", jobID,
		[]models.WordStatus{models.WordFixed, models.WordAuto}).Error; err != nil {
		return nil, err
	}
	fixes := make([]final.Fix, len(checks))
	for i, c := range checks {
		fixes[i] = final.Fix{Start: c.Start, End: c.End, Heard: c.Heard, Answer: c.Answer, Everywhere: c.Unknown}
	}
	return fixes, nil
}

// JobDeleted removes the questions of a deleted recording. What the user taught stays.
func (s *Service) JobDeleted(ctx context.Context, jobID string) error {
	return s.change(ctx, func(tx *gorm.DB) error {
		if err := tx.Delete(&models.WordCheck{}, "transcription_job_id = ? AND status <> ?", jobID, models.WordFixed).Error; err != nil {
			return err
		}
		return tx.Delete(&models.WordScan{}, "transcription_job_id = ?", jobID).Error
	})
}

// Clip returns the sound around a word.
func (s *Service) Clip(ctx context.Context, id uint) (audioPath string, start, end float64, err error) {
	var check models.WordCheck
	if err := first(s.db.WithContext(ctx), &check, id); err != nil {
		return "", 0, 0, err
	}
	var job models.TranscriptionJob
	if err := s.db.WithContext(ctx).Select("audio_path").First(&job, "id = ?", check.TranscriptionJobID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			err = ErrNotFound
		}
		return "", 0, 0, err
	}
	return job.AudioPath, max(0, check.Start-2), check.End + 1.5, nil
}

func (s *Service) change(ctx context.Context, fn func(tx *gorm.DB) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.WithContext(ctx).Transaction(fn)
}

func first(tx *gorm.DB, dest any, id uint) error {
	err := tx.First(dest, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	}
	return err
}

func clean(text string) (string, error) {
	text = strings.Join(strings.Fields(text), " ")
	if final.Key(text) == "" || len([]rune(text)) > 100 {
		return "", ErrBadWord
	}
	return text, nil
}
