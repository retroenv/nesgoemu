// Package screen handles PPU screen drawing.
package screen

import (
	"fmt"
	"image"
	"image/color"

	"github.com/retroenv/nesgoemu/internal/stateio"
)

const (
	Width  = 256
	Height = 240
)

const (
	// PixelEmphasisShift is the position of the three emphasis bits in a pixel value.
	PixelEmphasisShift = 6
	// PixelValues is the number of different pixel values: 64 color indexes for each of
	// the eight emphasis values.
	PixelValues = 1 << (PixelEmphasisShift + 3)

	// DotPhases is the number of PPU dots after which the color subcarrier phase repeats.
	DotPhases = 3

	colorIndexMask = 1<<PixelEmphasisShift - 1
	emphasisMask   = 7
)

// Frame holds the PPU output of one picture as pixel values. A video signal filter
// uses it, because the RGB image does not keep the color index and the emphasis bits.
type Frame struct {
	// LinePhases holds the PPU dot counter modulo DotPhases at the first pixel of each line.
	// It sets the phase of the color subcarrier for the line.
	LinePhases [Height]uint8
	// Pixels holds one value for each pixel. Bits 5-0 are the color index. Bits 8-6
	// are the emphasis bits, with bit 6 from PPUMASK bit 5.
	Pixels [Width * Height]uint16
}

// Screen implements PPU screen drawing support.
type Screen struct {
	back  *image.RGBA // rendering in progress image
	front *image.RGBA // currently visible image

	backFrame  *Frame // pixel values of the rendering in progress image
	frontFrame *Frame // pixel values of the currently visible image
}

// New returns a new screen manager.
func New() *Screen {
	return &Screen{
		back:  image.NewRGBA(image.Rect(0, 0, Width, Height)),
		front: image.NewRGBA(image.Rect(0, 0, Width, Height)),

		backFrame:  &Frame{},
		frontFrame: &Frame{},
	}
}

// SetPixel sets a pixel in the rendering image and its pixel value.
func (s *Screen) SetPixel(x, y int, colorIndex, emphasis byte, color color.RGBA) {
	if uint(x) >= Width || uint(y) >= Height {
		return
	}

	index := y*s.back.Stride + x*4
	pixels := s.back.Pix[index : index+4]
	pixels[0] = color.R
	pixels[1] = color.G
	pixels[2] = color.B
	pixels[3] = color.A

	s.backFrame.Pixels[y*Width+x] = PixelValue(colorIndex, emphasis)
}

// SetLinePhase sets the subcarrier phase of a line in the rendering image.
func (s *Screen) SetLinePhase(y int, phase uint8) {
	if uint(y) >= Height {
		return
	}
	s.backFrame.LinePhases[y] = phase
}

// Image returns the rendered image to display.
func (s *Screen) Image() *image.RGBA {
	return s.front
}

// Frame returns the pixel values of the rendered image to display.
func (s *Screen) Frame() *Frame {
	return s.frontFrame
}

// FinishRendering finishes rendering by switching the visible image with the rendered one.
func (s *Screen) FinishRendering() {
	s.front, s.back = s.back, s.front
	s.frontFrame, s.backFrame = s.backFrame, s.frontFrame
}

// TransferState transfers stopped Screen state. The system owns the record version.
// The state does not include the pixel values. They are display output only, and
// the next picture replaces them.
func (s *Screen) TransferState(archive *stateio.Archive) error {
	if err := archive.Bytes(s.front.Pix); err != nil {
		return fmt.Errorf("transferring screen state: %w", err)
	}
	if err := archive.Bytes(s.back.Pix); err != nil {
		return fmt.Errorf("transferring screen state: %w", err)
	}
	return nil
}

// PixelValue returns the pixel value of a color index and an emphasis value.
func PixelValue(colorIndex, emphasis byte) uint16 {
	return uint16(emphasis&emphasisMask)<<PixelEmphasisShift | uint16(colorIndex&colorIndexMask)
}
