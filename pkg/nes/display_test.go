package nes

import (
	"testing"
	"time"

	"github.com/retroenv/nesgoemu/pkg/display"
	"github.com/retroenv/nesgoemu/pkg/ppu"
	"github.com/retroenv/retrogolib/arch/system/nes/cartridge"
	"github.com/retroenv/retrogolib/assert"
	"github.com/retroenv/retrogolib/host/gui"
	"github.com/retroenv/retrogolib/host/renderer"
)

func TestDisplayFilterShowsPPUFrames(t *testing.T) {
	sys, err := NewSystem(NewOptions(WithCartridge(cartridge.New()), WithSavePath("")))
	assert.NoError(t, err)
	device, ok := sys.Bus.PPU.(*ppu.PPU)
	assert.True(t, ok)

	stop, err := sys.startDisplayFilter(t.Context(), display.Config{
		Mode: display.ModeSVideo,
	})
	assert.NoError(t, err)
	defer stop()

	assert.Equal(t, gui.Dimensions{
		ScaleFactor: 1,

		Height: display.Height,
		Width:  display.Width,
	}, sys.Dimensions())
	assert.Equal(t, display.Width, sys.Image().Bounds().Dx())
	assert.Equal(t, display.Height, sys.Image().Bounds().Dy())

	// Without rendering, the PPU shows the backdrop color of palette RAM.
	device.Palette().Write(0, 0x30)
	device.Step(2 * 262 * 341)

	center := display.Height/2 - display.Height/2%display.Scale + 1
	deadline := time.Now().Add(5 * time.Second)
	for sys.Image().RGBAAt(display.Width/2, center).G == 0 {
		if time.Now().After(deadline) {
			t.Fatal("display filter did not show the PPU frame")
		}
		time.Sleep(time.Millisecond)
	}

	// The PPU image stays unfiltered.
	assert.Equal(t, 256, device.Image().Bounds().Dx())
}

func TestDisplayFilterOption(t *testing.T) {
	opts := NewOptions(WithDisplayFilter(display.ModeComposite))
	assert.Equal(t, display.ModeComposite, opts.displayFilter)
	assert.Equal(t, display.ModeNone, NewOptions().displayFilter)
}

// TestStartAppliesDisplayFilter checks that Start gives the filtered picture to
// the GUI renderer.
func TestStartAppliesDisplayFilter(t *testing.T) {
	tests := []struct {
		mode  display.Mode
		width int
	}{
		{mode: display.ModeNone, width: 256},
		{mode: display.ModeCRT, width: display.Width},
	}

	for _, tt := range tests {
		t.Run(tt.mode.String(), func(t *testing.T) {
			recorder := &guiRecorder{}
			unregister := gui.Register("recorder", 0, renderer.Renderer[gui.Initializer]{
				Setup: recorder.setup,
			})
			defer unregister()

			err := Start(t.Context(), WithCartridge(cartridge.New()), WithSavePath(""),
				WithDisabledAudio(), WithDisplayFilter(tt.mode))
			assert.NoError(t, err)
			assert.Equal(t, tt.width, recorder.dimensions.Width)
			assert.Equal(t, tt.width, recorder.imageWidth)
		})
	}
}

func TestNativeDisplayFilter(t *testing.T) {
	device, err := NewNative(NativeOptions{
		DisplayFilter: display.ModeCRT,
	})
	assert.NoError(t, err)
	assert.Equal(t, filterDimensions(), device.Dimensions())

	center := display.Height/2 - display.Height/2%display.Scale + 1
	assert.Equal(t, uint8(0), device.Image().RGBAAt(display.Width/2, center).G)

	// Without rendering, the PPU shows the backdrop color of palette RAM.
	device.Write(0x2006, 0x3f)
	device.Write(0x2006, 0x00)
	device.Write(0x2007, 0x30)
	device.Advance(3 * ntscCPUCyclesPerFrame)

	// The first call after a finished frame shows it, without a wait.
	img := device.Image()
	assert.Equal(t, display.Width, img.Bounds().Dx())
	assert.True(t, img.RGBAAt(display.Width/2, center).G > 0)
	assert.Equal(t, img, device.Image())
}

func TestNativeWithoutDisplayFilter(t *testing.T) {
	device, err := NewNative(NativeOptions{})
	assert.NoError(t, err)
	assert.Equal(t, 256, device.Dimensions().Width)
	assert.Equal(t, 256, device.Image().Bounds().Dx())
}

func TestFrameBlendingNeedsDisplayFilter(t *testing.T) {
	_, err := NewNative(NativeOptions{
		FrameBlending: true,
	})
	assert.ErrorIs(t, err, ErrFrameBlendingWithoutFilter)

	err = Start(t.Context(), WithCartridge(cartridge.New()), WithSavePath(""),
		WithDisabledAudio(), WithFrameBlending())
	assert.ErrorIs(t, err, ErrFrameBlendingWithoutFilter)
}

func TestNativeFrameBlending(t *testing.T) {
	device, err := NewNative(NativeOptions{
		DisplayFilter: display.ModeCRT,
		FrameBlending: true,
	})
	assert.NoError(t, err)

	// Without rendering, the PPU shows the backdrop color of palette RAM.
	device.Write(0x2006, 0x3f)
	device.Write(0x2006, 0x00)
	device.Write(0x2007, 0x30)
	device.Advance(3 * ntscCPUCyclesPerFrame)

	center := display.Height/2 - display.Height/2%display.Scale + 1
	assert.True(t, device.Image().RGBAAt(display.Width/2, center).G > 0)
}

func TestNativeRejectsUnknownDisplayFilter(t *testing.T) {
	_, err := NewNative(NativeOptions{
		DisplayFilter: display.Mode(9),
	})
	assert.ErrorIs(t, err, display.ErrUnknownMode)
}

// guiRecorder is a GUI renderer that records one picture and then stops.
type guiRecorder struct {
	dimensions gui.Dimensions
	imageWidth int
}

func (r *guiRecorder) setup(backend gui.Backend) (func() (bool, error), func(), error) {
	render := func() (bool, error) {
		r.dimensions = backend.Dimensions()
		r.imageWidth = backend.Image().Bounds().Dx()
		return false, nil
	}

	return render, func() {}, nil
}
