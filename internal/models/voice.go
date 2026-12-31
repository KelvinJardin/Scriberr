package models

import "time"

// Person is someone whose voice Scriberr knows.
type Person struct {
	ID        uint      `json:"id" gorm:"primaryKey;autoIncrement"`
	Name      string    `json:"name" gorm:"type:varchar(100);not null;uniqueIndex"`
	CreatedAt time.Time `json:"created_at" gorm:"autoCreateTime"`
}

// VoiceStatus is what is known about a voice in a recording.
type VoiceStatus string

const (
	VoicePending   VoiceStatus = "pending"   // nobody has named it yet
	VoiceAuto      VoiceStatus = "auto"      // named by voice match; does not train the person
	VoiceConfirmed VoiceStatus = "confirmed" // named by the user; trains the person
	VoiceIgnored   VoiceStatus = "ignored"   // the user does not want to name it
)

// VoiceSample is the voiceprint of one speaker label in one recording.
type VoiceSample struct {
	ID                 uint        `gorm:"primaryKey;autoIncrement"`
	TranscriptionJobID string      `gorm:"type:varchar(36);not null;uniqueIndex:idx_voice_job_speaker"`
	Speaker            string      `gorm:"type:varchar(50);not null;uniqueIndex:idx_voice_job_speaker"`
	Embedding          []float32   `gorm:"serializer:json;type:text;not null"` // unit length
	Seconds            float64     `gorm:"not null"`                           // speech used for the voiceprint
	ClipStart          float64     `gorm:"not null"`
	ClipEnd            float64     `gorm:"not null"`
	Quote              string      `gorm:"type:text"` // what is said in the clip
	Status             VoiceStatus `gorm:"type:varchar(20);not null;index"`
	PersonID           *uint       `gorm:"index"`
	NotPeople          []uint      `gorm:"serializer:json;type:text"` // people the user said this is not
	CreatedAt          time.Time   `gorm:"autoCreateTime"`
	UpdatedAt          time.Time   `gorm:"autoUpdateTime"`
}

// VoiceScan records which run of a job had its voices read.
type VoiceScan struct {
	TranscriptionJobID string `gorm:"primaryKey;type:varchar(36)"`
	ExecutionID        string `gorm:"type:varchar(36)"`
	Done               bool   `gorm:"not null"`
	Attempts           int    `gorm:"not null"`
	Error              string `gorm:"type:text"`
	UpdatedAt          time.Time
}
