package display

import (
	"math"
	"testing"

	"github.com/retroenv/nesgoemu/pkg/ppu/screen"
	"github.com/retroenv/retrogolib/assert"
)

func TestPixelWeightsAreNormalized(t *testing.T) {
	initTables()

	for position, weights := range pixelWeights {
		var sum float32
		for _, weight := range weights {
			sum += weight
		}
		assert.True(t, math.Abs(float64(sum)-1) < 1e-6, "position %d sum %f", position, sum)
	}

	// The center column of a pixel is symmetric.
	assert.Equal(t, pixelWeights[1][0], pixelWeights[1][2])
}

func TestScanWeights(t *testing.T) {
	initTables()

	// The center row of a line has the full weight of the line.
	assert.Equal(t, float32(1), scanWeights[1][1])

	// The outer rows are 1/3 line from the line center: 2^(-8/9).
	want := math.Exp2(hardScan / 9)
	assert.True(t, math.Abs(float64(scanWeights[0][1])-want) < 1e-6, "%f", scanWeights[0][1])
	assert.Equal(t, scanWeights[0][1], scanWeights[2][1])
	assert.Equal(t, scanWeights[0][0], scanWeights[2][2])
}

func TestMaskRowLetsOneChannelThrough(t *testing.T) {
	initTables()

	for column := range Width {
		for channel := range channels {
			want := float32(maskDark) * brightBoost
			if column%channels == channel {
				want = maskLight * brightBoost
			}
			assert.Equal(t, want, maskRow[column*channels+channel])
		}
	}
}

func TestBrightBoostKeepsMeanLight(t *testing.T) {
	initTables()

	// The scanlines keep about 75% of the light and the mask keeps 5/6.
	assert.True(t, math.Abs(float64(brightBoost)-1.594) < 0.01, "boost %f", brightBoost)

	// A flat gray that does not clip keeps its mean light.
	gray := linearBytes[98]
	lines := [kernelTaps][]float32{
		flatRow(gray),
		flatRow(gray),
		flatRow(gray),
	}
	mean := meanComposedLight(lines)
	assert.True(t, math.Abs(mean/float64(gray)-1) < 0.02, "mean %f, gray %f", mean, gray)
}

// TestBrightBoostClipping checks the clip level and the light of white that the
// brightBoost comment gives.
func TestBrightBoostClipping(t *testing.T) {
	initTables()

	// The brightest output row has the scan weight 1 and the gain maskLight.
	clipLinear := 1 / (maskLight * brightBoost)
	clipByte := linearToSRGB(float64(clipLinear)) * 255
	assert.True(t, math.Abs(clipByte-170) < 5, "clip level %f", clipByte)

	white := [kernelTaps][]float32{flatRow(1), flatRow(1), flatRow(1)}
	mean := meanComposedLight(white)
	assert.True(t, math.Abs(mean-0.73) < 0.02, "white light %f", mean)
}

// meanComposedLight returns the mean linear light of the output rows of a line.
func meanComposedLight(lines [kernelTaps][]float32) float64 {
	var dst [Scale][]uint8
	for subRow := range dst {
		dst[subRow] = make([]uint8, Width*bytesPerPixel)
	}
	composeLine(lines, dst)

	var sum float64
	for _, row := range dst {
		for column := range Width {
			for channel := range channels {
				sum += float64(linearBytes[row[column*bytesPerPixel+channel]])
			}
		}
	}

	return sum / float64(Scale*Width*channels)
}

func flatRow(value float32) []float32 {
	row := make([]float32, Width*channels)
	for index := range row {
		row[index] = value
	}

	return row
}

func TestEncodeLinear(t *testing.T) {
	initTables()

	assert.Equal(t, uint8(0), encodeLinear(-1))
	assert.Equal(t, uint8(0), encodeLinear(0))
	assert.Equal(t, uint8(255), encodeLinear(1))
	assert.Equal(t, uint8(255), encodeLinear(2))

	for value := range 256 {
		assert.Equal(t, uint8(value), encodeLinear(linearBytes[value]), "value %d", value)
	}
}

func TestExpandPixelsKeepsFlatColor(t *testing.T) {
	colors := &[screen.PixelValues][channels]float32{}
	colors[1] = [channels]float32{0.25, 0.5, 0.75}
	var pixels [screen.Width]uint16
	for x := range pixels {
		pixels[x] = 1
	}

	row := make([]float32, Width*channels)
	expandPixels(newExpandTable(colors), pixels[:], row)

	// Away from the borders, the normalized kernel keeps a flat color.
	for column := Scale; column < Width-Scale; column++ {
		for channel := range channels {
			got := row[column*channels+channel]
			assert.True(t, math.Abs(float64(got-colors[1][channel])) < 1e-6, "column %d", column)
		}
	}
	// The border column mixes with black outside of the picture.
	assert.True(t, row[0] < colors[1][0])
}
