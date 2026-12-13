package mixer

import (
	"math"
	"testing"

	"github.com/retroenv/retrogolib/assert"
)

const tolerance = 0.00001

func TestMixSilence(t *testing.T) {
	assert.Equal(t, 0.0, Mix(0, 0, 0, 0, 0))
}

func TestPulseChannelsAreInterchangeable(t *testing.T) {
	assert.Equal(t, Mix(15, 0, 0, 0, 0), Mix(0, 15, 0, 0, 0))
}

func TestPulseLevelsFollowDACCurve(t *testing.T) {
	tests := []struct {
		name string

		expected float64
		pulse1   byte
		pulse2   byte
	}{
		{"single channel", 0.149376, 15, 0},
		{"both channels", 0.258479, 15, 15},
		{"half volume", 0.157697, 8, 8},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertNear(t, tt.expected, Mix(tt.pulse1, tt.pulse2, 0, 0, 0))
		})
	}
}

func TestTriangleNoiseAndDMCShareOnePath(t *testing.T) {
	tests := []struct {
		name string

		dmc      byte
		expected float64
		noise    byte
		triangle byte
	}{
		{"triangle only", 0, 0.246411, 0, 15},
		{"noise only", 0, 0.174431, 15, 0},
		{"dmc only", 127, 0.574264, 0, 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertNear(t, tt.expected, Mix(0, 0, tt.triangle, tt.noise, tt.dmc))
		})
	}
}

func TestMixStaysWithinSampleRange(t *testing.T) {
	for pulse1 := range byte(16) {
		for triangle := range byte(16) {
			for _, dmc := range []byte{0, 64, 127} {
				level := Mix(pulse1, pulse1, triangle, triangle, dmc)
				assert.GreaterOrEqual(t, level, 0.0)
				assert.LessOrEqual(t, level, 1.0)
			}
		}
	}
}

// assertNear checks a floating point value with a small tolerance.
func assertNear(t *testing.T, expected, actual float64) {
	t.Helper()

	if math.Abs(expected-actual) > tolerance {
		assert.Fail(t, "values differ", "expected", expected, "actual", actual)
	}
}
