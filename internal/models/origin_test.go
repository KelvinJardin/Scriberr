package models

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOriginFromTitle(t *testing.T) {
	for title, want := range map[string][2]string{
		"teams-20260909-140657":            {"work-pc", "teams-call"},
		"calls: Alexandra 20261230-101500": {"phone", "phone-call"},
		"voice: g2-20261230-101500":        {"glasses", "in-person"},
		"voice: My recording 12":           {"phone", "in-person"},
		"in-person: aside-20261230-101500": {"glasses", "in-person"},
		"in-person: lunch":                 {"phone", "in-person"},
		"Some title":                       {"unknown", "unknown"},
	} {
		device, setting := OriginFromTitle(title)
		require.Equal(t, want, [2]string{device, setting}, title)
	}
	at := TimeFromTitle("voice: g2-20261230-101500")
	require.Equal(t, "2026-12-30 10:15:00", at.Format("2006-01-02 15:04:05"))
	require.Nil(t, TimeFromTitle("call 12345678"))
	require.Nil(t, TimeFromTitle("20261399-101500"))

	// What the sender said wins over the name.
	title := "voice: g2-20261230-101500"
	j := TranscriptionJob{Title: &title, Setting: "phone-call"}
	j.SetOrigin("x.wav")
	require.Equal(t, "glasses", j.Device)
	require.Equal(t, "phone-call", j.Setting)
}
