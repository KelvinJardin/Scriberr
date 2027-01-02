package models

import (
	"regexp"
	"slices"
	"strings"
	"time"
)

// Where a recording was made, and what it is.
var (
	Devices  = []string{"glasses", "phone", "work-pc", "unknown"}
	Settings = []string{"teams-call", "phone-call", "in-person", "unknown"}
)

// IsDevice tells whether a value can be stored as the device of a recording.
func IsDevice(device string) bool { return slices.Contains(Devices, device) }

// IsSetting tells whether a value can be stored as the setting of a recording.
func IsSetting(setting string) bool { return slices.Contains(Settings, setting) }

// OriginFromTitle works out where a recording comes from when the sender did not say so.
// The recorders use these names: teams-<time>, and <folder>: <file> for the phone folders.
func OriginFromTitle(title string) (device, setting string) {
	folder, file, _ := strings.Cut(title, ":")
	file = strings.TrimSpace(file)
	from := func(glasses string) string {
		if strings.HasPrefix(file, glasses) {
			return "glasses"
		}
		return "phone"
	}
	switch {
	case strings.HasPrefix(title, "teams-"), folder == "teams":
		return "work-pc", "teams-call"
	case folder == "calls":
		return "phone", "phone-call"
	case folder == "voice":
		return from("g2-"), "in-person"
	case folder == "in-person":
		return from("aside-"), "in-person"
	}
	return "unknown", "unknown"
}

var timeInTitle = regexp.MustCompile(`\d{8}-\d{6}`)

// TimeFromTitle reads the local time that the recorders put in the name, or returns nil.
func TimeFromTitle(title string) *time.Time {
	at, err := time.ParseInLocation("20060102-150405", timeInTitle.FindString(title), time.Local)
	if err != nil {
		return nil
	}
	return &at
}

// SetOrigin fills in what is not known yet about where the recording comes from.
// The name of the sound file is used when the title says nothing.
func (j *TranscriptionJob) SetOrigin(filename string) {
	title := ""
	if j.Title != nil {
		title = *j.Title
	}
	device, setting := OriginFromTitle(title)
	if device == "unknown" {
		device, setting = OriginFromTitle(filename)
	}
	if j.Device == "" {
		j.Device = device
	}
	if j.Setting == "" {
		j.Setting = setting
	}
	if j.RecordedAt == nil {
		if j.RecordedAt = TimeFromTitle(title); j.RecordedAt == nil {
			j.RecordedAt = TimeFromTitle(filename)
		}
	}
}
