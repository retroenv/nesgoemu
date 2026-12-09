package display

import (
	"math"
	"testing"

	"github.com/retroenv/nesgoemu/pkg/ppu"
	"github.com/retroenv/nesgoemu/pkg/ppu/screen"
	"github.com/retroenv/retrogolib/assert"
)

func TestNormalizedSignalLevels(t *testing.T) {
	tests := []struct {
		name  string
		phase int
		pixel uint16

		volts float64
	}{
		{name: "white $20 has no modulation", phase: 3, pixel: 0x20, volts: 1.100},
		{name: "gray $00 uses the high level", phase: 7, pixel: 0x00, volts: 0.616},
		{name: "black $0F uses the row 1 low level", phase: 0, pixel: 0x0f, volts: 0.312},
		{name: "$3E uses the row 1 low level", phase: 5, pixel: 0x3e, volts: 0.312},
		{name: "$0D uses the low level", phase: 2, pixel: 0x0d, volts: 0.228},
		{name: "hue 1 is high at phase 0", phase: 0, pixel: 0x01, volts: 0.616},
		{name: "hue 1 is high at phase 4", phase: 4, pixel: 0x01, volts: 0.616},
		{name: "hue 1 is low at phase 5", phase: 5, pixel: 0x01, volts: 0.228},
		{name: "hue 1 is low at phase 10", phase: 10, pixel: 0x01, volts: 0.228},
		{name: "hue 1 is high at phase 11", phase: 11, pixel: 0x01, volts: 0.616},
		{name: "red emphasis attenuates in the hue C phase", phase: 0, pixel: 0x1<<6 | 0x20, volts: 0.896},
		{name: "red emphasis is off outside the hue C phase", phase: 6, pixel: 0x1<<6 | 0x20, volts: 1.100},
		{name: "all emphasis bits attenuate at all phases", phase: 9, pixel: 0x7<<6 | 0x10, volts: 0.676},
		{name: "emphasis does not change $xE", phase: 1, pixel: 0x7<<6 | 0x0e, volts: 0.312},
		{name: "emphasis attenuates $xD", phase: 1, pixel: 0x7<<6 | 0x2d, volts: 0.448},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			want := (tt.volts - signalBlack) / (signalWhite - signalBlack)
			got := float64(normalizedSignal(tt.pixel, tt.phase))
			assert.True(t, math.Abs(want-got) < 1e-6, "want %f, got %f", want, got)
		})
	}
}

func TestSignalTablesLuma(t *testing.T) {
	tables := newSignalTables()
	white := float64(tables.luma[0x20])
	assert.True(t, math.Abs(white-1) < 1e-6, "white luma %f", white)
	assert.Equal(t, float32(0), tables.luma[0x0f])

	// A square wave between the low and high level has the mean of the levels.
	want := ((0.616+0.228)/2 - signalBlack) / (signalWhite - signalBlack)
	got := float64(tables.luma[0x06])
	assert.True(t, math.Abs(want-got) < 1e-6, "want %f, got %f", want, got)
}

// TestDecoderMatchesDefaultPalette decodes flat color fields and compares them with
// the default display palette. The palette comes from a 2C02 signal model, so the
// difference shows errors in the signal levels, the hue phases, or the decoder.
func TestDecoderMatchesDefaultPalette(t *testing.T) {
	palette := ppu.DefaultDisplayPalette()
	dec := newNTSCDecoder(newSignalTables(), true)

	rmsError := func(count int) float64 {
		var sum float64
		for pixel := range count {
			got := decodeFlatField(dec, uint16(pixel), 0)
			want := palette[pixel]
			for channel, value := range [channels]uint8{want.R, want.G, want.B} {
				difference := got[channel] - float64(value)
				sum += difference * difference
			}
		}
		return math.Sqrt(sum / float64(count*channels))
	}

	withoutEmphasis := rmsError(64)
	t.Logf("RMS error without emphasis %.2f", withoutEmphasis)
	assert.True(t, withoutEmphasis < 9.5, "RMS error without emphasis %f", withoutEmphasis)
	withEmphasis := rmsError(screen.PixelValues)
	t.Logf("RMS error with emphasis %.2f", withEmphasis)
	assert.True(t, withEmphasis < 8.7, "RMS error with emphasis %f", withEmphasis)
}

func TestDecoderPrimaryHues(t *testing.T) {
	dec := newNTSCDecoder(newSignalTables(), true)
	tests := []struct {
		name  string
		pixel uint16

		dominant int
	}{
		{name: "$16 is red", pixel: 0x16, dominant: 0},
		{name: "$1A is green", pixel: 0x1a, dominant: 1},
		{name: "$12 is blue", pixel: 0x12, dominant: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rgb := decodeFlatField(dec, tt.pixel, 0)
			for channel := range channels {
				if channel != tt.dominant {
					assert.True(t, rgb[tt.dominant] > rgb[channel]+50, "%v", rgb)
				}
			}
		})
	}
}

func TestCompositeDecodesGraysLikeSVideo(t *testing.T) {
	tables := newSignalTables()
	svideo := newNTSCDecoder(tables, true)
	composite := newNTSCDecoder(tables, false)

	for _, pixel := range []uint16{0x00, 0x0f, 0x10, 0x20, 0x2d, 0x3d} {
		want := decodeFlatField(svideo, pixel, 1)
		got := decodeFlatField(composite, pixel, 1)
		for channel := range channels {
			assert.True(t, math.Abs(want[channel]-got[channel]) < 1, "pixel %02x: %v %v", pixel, want, got)
		}
	}
}

// TestCompositeLinePhaseMovesArtifacts checks that the line phase moves the color
// artifacts of a composite line. The pattern of a line repeats after 3 lines.
func TestCompositeLinePhaseMovesArtifacts(t *testing.T) {
	dec := newNTSCDecoder(newSignalTables(), false)
	var pixels [screen.Width]uint16
	for x := range pixels {
		pixels[x] = 0x0f
		if x%2 == 0 {
			pixels[x] = 0x30
		}
	}

	rows := make([][]float32, 4)
	for phase := range rows {
		rows[phase] = make([]float32, Width*channels)
		dec.decodeLine(pixels[:], uint8(phase%3), rows[phase])
	}

	assert.NotEqual(t, rows[0], rows[1])
	assert.NotEqual(t, rows[1], rows[2])
	assert.Equal(t, rows[0], rows[3])
}

func TestDecodeLineBorderIsBlack(t *testing.T) {
	dec := newNTSCDecoder(newSignalTables(), true)
	var pixels [screen.Width]uint16
	for x := range pixels {
		pixels[x] = 0x0f
	}
	row := make([]float32, Width*channels)
	dec.decodeLine(pixels[:], 0, row)

	for index, value := range row {
		assert.Equal(t, float32(0), value, "index %d", index)
	}
}

// decodeFlatField decodes a line of one pixel value and returns the encoded RGB
// value of the center column in the range 0 to 255.
func decodeFlatField(dec *ntscDecoder, pixel uint16, dotPhase uint8) [channels]float64 {
	var pixels [screen.Width]uint16
	for x := range pixels {
		pixels[x] = pixel
	}

	row := make([]float32, Width*channels)
	dec.decodeLine(pixels[:], dotPhase, row)

	var rgb [channels]float64
	center := Width / 2 * channels
	for channel := range channels {
		rgb[channel] = 255 * linearToSRGB(float64(row[center+channel]))
	}
	return rgb
}
