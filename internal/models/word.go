package models

import "time"

// Term is a name or word that the user wants Scriberr to know.
type Term struct {
	ID        uint      `json:"id" gorm:"primaryKey;autoIncrement"`
	Text      string    `json:"text" gorm:"type:varchar(100);not null"`
	Key       string    `json:"-" gorm:"type:varchar(100);not null;uniqueIndex"` // Text without capitals and signs
	Ignored   bool      `json:"ignored" gorm:"not null;default:false"`           // do not ask about it, and do not listen for it
	CreatedAt time.Time `json:"created_at" gorm:"autoCreateTime"`
}

// WordStatus is what is known about a word that may be wrong.
type WordStatus string

const (
	WordOpen    WordStatus = "open"    // waits for the user
	WordRight   WordStatus = "right"   // the user said that it is right
	WordFixed   WordStatus = "fixed"   // Answer replaces it, because the user said so
	WordAuto    WordStatus = "auto"    // Answer replaces it, because the user corrected the same mistake before
	WordIgnored WordStatus = "ignored" // the user does not care
)

// WordCheck is a word, or a few words, of a transcript that may be wrong.
type WordCheck struct {
	ID                 uint       `gorm:"primaryKey;autoIncrement"`
	TranscriptionJobID string     `gorm:"type:varchar(36);not null;index"`
	Start              float64    `gorm:"not null"`
	End                float64    `gorm:"not null"`
	Heard              string     `gorm:"type:text;not null"` // as it is in the transcript, without signs around it
	Key                string     `gorm:"type:text;not null;index"`
	Before             string     `gorm:"type:text"` // the words around it
	After              string     `gorm:"type:text"`
	Options            []string   `gorm:"serializer:json;type:text"` // other ways to hear it
	Count              int        `gorm:"not null;default:1"`        // how often it is in the recording
	Unknown            bool       `gorm:"not null;default:false"`    // not a word that Scriberr knows
	Score              float64    `gorm:"not null;default:0"`        // how sure the transcriber was
	Status             WordStatus `gorm:"type:varchar(10);not null;index"`
	Answer             string     `gorm:"type:text"`
	TermID             *uint      // the term that the answer added
	GroupID            *uint      `gorm:"index"` // the answer that settled this one too
	CreatedAt          time.Time  `gorm:"autoCreateTime"`
	UpdatedAt          time.Time  `gorm:"autoUpdateTime"`
}

// WordScan records which run of a job had its words looked at.
type WordScan struct {
	TranscriptionJobID string `gorm:"primaryKey;type:varchar(36)"`
	ExecutionID        string `gorm:"type:varchar(36)"`
	Done               bool   `gorm:"not null"`
	Attempts           int    `gorm:"not null"`
	Error              string `gorm:"type:text"`
	UpdatedAt          time.Time
}
