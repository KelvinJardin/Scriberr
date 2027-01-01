package models

import (
	"database/sql/driver"
	"encoding/binary"
	"fmt"
	"math"
	"time"
)

// Person is someone whose voice Scriberr knows.
type Person struct {
	ID        uint      `json:"id" gorm:"primaryKey;autoIncrement"`
	Name      string    `json:"name" gorm:"type:varchar(100);not null;uniqueIndex"`
	IsMe      bool      `json:"is_me" gorm:"not null;default:false"` // the user
	CreatedAt time.Time `json:"created_at" gorm:"autoCreateTime"`
}

// VoiceStatus is what is known about a voice in a recording.
type VoiceStatus string

const (
	VoicePending   VoiceStatus = "pending"   // nobody has named it yet
	VoiceAuto      VoiceStatus = "auto"      // named by voice match; does not train the person
	VoiceConfirmed VoiceStatus = "confirmed" // named by the user; trains the person
	VoiceIgnored   VoiceStatus = "ignored"   // the user does not know who it is
)

// VoiceSample is the voiceprint of one speaker label in one recording.
type VoiceSample struct {
	ID                 uint        `gorm:"primaryKey;autoIncrement"`
	TranscriptionJobID string      `gorm:"type:varchar(36);not null;uniqueIndex:idx_voice_job_speaker"`
	Speaker            string      `gorm:"type:varchar(50);not null;uniqueIndex:idx_voice_job_speaker"`
	Embedding          []float32   `gorm:"serializer:json;type:text;not null"` // unit length
	Seconds            float64     `gorm:"not null"`                           // speech used for the voiceprint
	Status             VoiceStatus `gorm:"type:varchar(20);not null;index"`
	PersonID           *uint       `gorm:"index"`
	NotPeople          []uint      `gorm:"serializer:json;type:text"` // people the user said this is not
	Settled            bool        `gorm:"not null;default:false"`    // the user kept the name although it sounds like someone else
	CreatedAt          time.Time   `gorm:"autoCreateTime"`
	UpdatedAt          time.Time   `gorm:"autoUpdateTime"`
}

// ClipVerdict is what the user said about one clip.
type ClipVerdict string

const (
	ClipUnheard ClipVerdict = ""    // no answer: the clip belongs to whoever its voice is
	ClipYes     ClipVerdict = "yes" // this is PersonID, also when its voice is someone else
	ClipNo      ClipVerdict = "no"  // this is not PersonID
)

// VoiceClip is a few seconds of a voice. A voice that the diarization mixed up
// can hold clips of several people.
type VoiceClip struct {
	ID        uint        `gorm:"primaryKey;autoIncrement"`
	SampleID  uint        `gorm:"not null;index"`
	Start     float64     `gorm:"not null"`
	End       float64     `gorm:"not null"`
	Quote     string      `gorm:"type:text"`
	Embedding Vector      `gorm:"type:blob;not null"` // unit length
	Verdict   ClipVerdict `gorm:"type:varchar(3);not null;default:''"`
	PersonID  *uint       `gorm:"index"` // who the verdict is about
}

// Vector is stored as little-endian 32-bit floats.
type Vector []float32

// Value implements driver.Valuer.
func (v Vector) Value() (driver.Value, error) {
	data := make([]byte, 0, 4*len(v))
	for _, x := range v {
		data = binary.LittleEndian.AppendUint32(data, math.Float32bits(x))
	}
	return data, nil
}

// Scan implements sql.Scanner.
func (v *Vector) Scan(value any) error {
	data, ok := value.([]byte)
	if !ok || len(data)%4 != 0 {
		return fmt.Errorf("not a vector: %T", value)
	}
	*v = make(Vector, len(data)/4)
	for i := range *v {
		(*v)[i] = math.Float32frombits(binary.LittleEndian.Uint32(data[4*i:]))
	}
	return nil
}

// VoiceScan records which run of a job had its voices read.
type VoiceScan struct {
	TranscriptionJobID string `gorm:"primaryKey;type:varchar(36)"`
	ExecutionID        string `gorm:"type:varchar(36)"`
	Done               bool   `gorm:"not null"`
	Attempts           int    `gorm:"not null"`
	Version            int    `gorm:"not null;default:0"` // how the voices were read; an older way is read again
	Error              string `gorm:"type:text"`
	UpdatedAt          time.Time
}
