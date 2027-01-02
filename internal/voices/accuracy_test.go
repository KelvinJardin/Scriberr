package voices

import (
	"testing"

	"scriberr/internal/models"

	"github.com/stretchr/testify/require"
)

func (f *fixture) teach(job, speaker, name string) {
	var v models.VoiceSample
	require.NoError(f, f.db.First(&v, "transcription_job_id = ? AND speaker = ?", job, speaker).Error)
	require.NoError(f, f.s.Name(ctx, v.ID, name))
}

func TestAccuracyLeavesTheRecordingOut(t *testing.T) {
	f := setup(t)
	f.job("a", map[string][]float32{"S0": voice(0, 0.95, 1), "S1": voice(1, 0.95, 2)})
	f.job("b", map[string][]float32{"S0": voice(0, 0.95, 3), "S1": voice(2, 0.95, 4)})
	f.job("c", map[string][]float32{"S0": voice(0, 0.75, 5)})
	f.scan()
	for _, x := range [][3]string{{"a", "S0", "Kelvin"}, {"a", "S1", "Andy"}, {"b", "S0", "Kelvin"}, {"b", "S1", "Mhairi"}, {"c", "S0", "Kelvin"}} {
		f.teach(x[0], x[1], x[2])
	}
	a, err := f.s.Accuracy(ctx)
	require.NoError(t, err)
	require.Equal(t, Score{Right: 2, Unsure: 1, Untested: 2}, a.Total)
	require.Equal(t, []Score{{Name: "Andy", Untested: 1}, {Name: "Kelvin", Right: 2, Unsure: 1}, {Name: "Mhairi", Untested: 1}}, a.People)
	require.Equal(t, []Score{{Name: "unknown", Right: 2, Unsure: 1, Untested: 2}}, a.Devices)
	require.Zero(t, a.StrangersNamed)
	require.Equal(t, 5, a.Strangers)
	require.Len(t, a.Problems, 1)
	require.Equal(t, "c", a.Problems[0].JobID)
	require.Less(t, a.LowestOwn, AutoPercent)
}

func TestAccuracyFindsMistakes(t *testing.T) {
	f := setup(t)
	// The brother sounds like Kelvin.
	f.job("a", map[string][]float32{"S0": voice(0, 0.97, 1)})
	f.job("b", map[string][]float32{"S0": voice(0, 0.97, 2)})
	f.scan()
	f.teach("a", "S0", "Kelvin")
	f.teach("b", "S0", "Brother")
	a, err := f.s.Accuracy(ctx)
	require.NoError(t, err)
	require.Equal(t, 2, a.Total.Untested)
	require.Equal(t, 2, a.StrangersNamed)
	require.Equal(t, TestStranger, a.Problems[0].Kind)
	require.GreaterOrEqual(t, a.HighestOther, AutoPercent)
}
