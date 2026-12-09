package screen

import (
	"image/color"
	"testing"

	"github.com/retroenv/retrogolib/assert"
)

func TestSetPixel(t *testing.T) {
	s := New()
	first := color.RGBA{
		R: 1,
		G: 2,
		B: 3,
		A: 4,
	}
	last := color.RGBA{
		R: 5,
		G: 6,
		B: 7,
		A: 8,
	}
	s.SetPixel(0, 0, 0x16, 0, first)
	s.SetPixel(Width-1, Height-1, 0x3f, 7, last)
	for _, point := range [][2]int{{-1, 0}, {Width, 0}, {0, -1}, {0, Height}} {
		s.SetPixel(point[0], point[1], 0x20, 1, color.RGBA{
			R: 255,
			A: 255,
		})
	}

	s.FinishRendering()
	assert.Equal(t, first, s.Image().RGBAAt(0, 0))
	assert.Equal(t, last, s.Image().RGBAAt(Width-1, Height-1))
	assert.Equal(t, color.RGBA{}, s.Image().RGBAAt(1, 0))

	frame := s.Frame()
	assert.Equal(t, uint16(0x16), frame.Pixels[0])
	assert.Equal(t, uint16(0x1ff), frame.Pixels[Width*Height-1])
	assert.Equal(t, uint16(0), frame.Pixels[1])
}

func TestPixelValue(t *testing.T) {
	assert.Equal(t, uint16(0x0d), PixelValue(0x0d, 0))
	assert.Equal(t, uint16(0x040|0x30), PixelValue(0x30, 1))
	assert.Equal(t, uint16(0x1c0|0x3f), PixelValue(0xff, 0xff))
	assert.Equal(t, 512, PixelValues)
}

func TestSetLinePhase(t *testing.T) {
	s := New()
	s.SetLinePhase(0, 2)
	s.SetLinePhase(Height-1, 1)
	s.SetLinePhase(Height, 2)
	s.SetLinePhase(-1, 2)

	s.FinishRendering()
	assert.Equal(t, uint8(2), s.Frame().LinePhases[0])
	assert.Equal(t, uint8(1), s.Frame().LinePhases[Height-1])

	// The back buffer keeps the values of the frame before.
	s.FinishRendering()
	assert.Equal(t, uint8(0), s.Frame().LinePhases[0])
}
