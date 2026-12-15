package display

import (
	"bytes"
	"image"
	"image/color"
	"testing"
	"time"

	"github.com/retroenv/nesgoemu/pkg/ppu"
	"github.com/retroenv/nesgoemu/pkg/ppu/screen"
	"github.com/retroenv/retrogolib/assert"
)

func TestParseMode(t *testing.T) {
	for _, mode := range []Mode{ModeNone, ModeCRT, ModeSVideo, ModeComposite} {
		parsed, err := ParseMode(mode.String())
		assert.NoError(t, err)
		assert.Equal(t, mode, parsed)
	}

	parsed, err := ParseMode("SVideo")
	assert.NoError(t, err)
	assert.Equal(t, ModeSVideo, parsed)

	_, err = ParseMode("royale")
	assert.ErrorIs(t, err, ErrUnknownMode)
	assert.Equal(t, "Mode(9)", Mode(9).String())
}

func TestNewRejectsModeNone(t *testing.T) {
	_, err := New(Config{
		Mode: ModeNone,
	}, defaultColor)
	assert.ErrorIs(t, err, ErrUnknownMode)
}

func TestNewSynchronousProcessesOnCaller(t *testing.T) {
	f, err := NewSynchronous(Config{
		Mode: ModeCRT,
	}, defaultColor)
	assert.NoError(t, err)

	f.Submit(flatFrame(0x30))
	f.Process()

	column := Width/2 - Width/2%channels
	row := Height/2 - Height/2%Scale + 1
	assert.True(t, f.Image().RGBAAt(column, row).G > 0)
}

// TestFrameBlendingStabilizesAlternatingFrames checks that a program that shows
// white on even frames and black on odd frames gets one steady gray picture.
func TestFrameBlendingStabilizesAlternatingFrames(t *testing.T) {
	for _, mode := range []Mode{ModeCRT, ModeSVideo, ModeComposite} {
		t.Run(mode.String(), func(t *testing.T) {
			white := filteredPixels(t, Config{
				Mode: mode,
			}, flatFrame(0x30))
			black := filteredPixels(t, Config{
				Mode: mode,
			}, flatFrame(0x0f))

			config := Config{
				FrameBlending: true,
				Mode:          mode,
			}
			even := filteredPixels(t, config, flatFrame(0x0f), flatFrame(0x30))
			odd := filteredPixels(t, config, flatFrame(0x30), flatFrame(0x0f))
			assert.Equal(t, even, odd)

			// The mixed color is between black and white.
			offset := centerOffset()
			assert.True(t, even[offset] > black[offset] && even[offset] < white[offset],
				"black %d, blended %d, white %d", black[offset], even[offset], white[offset])
		})
	}
}

// TestFrameBlendingUsesSubmittedPairs checks that a frame always blends with the
// frame submitted directly before it, also when the filter skips frames. A blend
// with an older frame of the same parity shows the flicker again.
func TestFrameBlendingUsesSubmittedPairs(t *testing.T) {
	config := Config{
		FrameBlending: true,
		Mode:          ModeCRT,
	}
	pair := filteredPixels(t, config, flatFrame(0x0f), flatFrame(0x30))
	skipped := filteredPixels(t, config, flatFrame(0x30), flatFrame(0x0f), flatFrame(0x30))
	assert.Equal(t, pair, skipped)
}

// TestFrameBlendingReusesRows checks that a render that uses the stored rows of
// the last render gives the same image as a render that converts both frames.
func TestFrameBlendingReusesRows(t *testing.T) {
	frames := movingFrames(4)
	for _, mode := range []Mode{ModeCRT, ModeSVideo, ModeComposite} {
		t.Run(mode.String(), func(t *testing.T) {
			config := Config{
				FrameBlending: true,
				Mode:          mode,
			}
			f, err := New(config, defaultColor)
			assert.NoError(t, err)
			t.Cleanup(f.Close)

			for index, frame := range frames {
				f.Submit(frame)
				f.Process()
				if index == 0 {
					continue
				}

				want := filteredPixels(t, config, frames[index-1], frame)
				assert.Equal(t, want, f.Image().Pix, "frame %d", index)
			}

			// After a skipped frame, the stored rows are of an older frame.
			f.Submit(frames[0])
			f.Submit(frames[1])
			f.Process()
			want := filteredPixels(t, config, frames[0], frames[1])
			assert.Equal(t, want, f.Image().Pix)
		})
	}
}

// TestFrameBlendingKeepsStillPictures checks that frame blending does not change
// a picture that stays the same, including the first frame.
func TestFrameBlendingKeepsStillPictures(t *testing.T) {
	frame := benchmarkFrame()
	plain := filteredPixels(t, Config{
		Mode: ModeComposite,
	}, frame)
	config := Config{
		FrameBlending: true,
		Mode:          ModeComposite,
	}
	assert.Equal(t, plain, filteredPixels(t, config, frame))
	assert.Equal(t, plain, filteredPixels(t, config, frame, frame))
}

func TestRenderWhiteAndBlack(t *testing.T) {
	for _, mode := range []Mode{ModeCRT, ModeSVideo, ModeComposite} {
		t.Run(mode.String(), func(t *testing.T) {
			f, err := New(Config{
				Mode: mode,
			}, defaultColor)
			assert.NoError(t, err)
			t.Cleanup(f.Close)
			dst := blackImage()

			f.render(flatFrame(0x0f), nil, dst)
			assert.Equal(t, opaqueBlack, dst.RGBAAt(Width/2, Height/2))

			f.render(flatFrame(0x30), nil, dst)
			// The center row of a line, in a red mask column: the lit channel is at
			// full brightness and the other channels are darker.
			column := Width/2 - Width/2%channels
			row := Height/2 - Height/2%Scale + 1
			pixel := dst.RGBAAt(column, row)
			assert.Equal(t, uint8(255), pixel.R)
			assert.True(t, pixel.G < pixel.R && pixel.G > 100, "%v", pixel)
			assert.Equal(t, pixel.G, pixel.B)
			assert.Equal(t, uint8(opaque), pixel.A)

			// The outer rows of a line are darker than the center row.
			outer := dst.RGBAAt(column, row-1)
			assert.True(t, outer.G < pixel.G, "%v %v", outer, pixel)
		})
	}
}

func TestFilterGoroutinePublishesFrames(t *testing.T) {
	f, err := New(Config{
		Mode: ModeCRT,
	}, defaultColor)
	assert.NoError(t, err)
	t.Cleanup(f.Close)

	first := f.Image()
	assert.Equal(t, opaqueBlack, first.RGBAAt(Width/2, Height/2+1))

	done := make(chan struct{})
	go func() {
		defer close(done)
		f.Run(t.Context())
	}()
	// The test context is canceled before the cleanup, so Run must return.
	t.Cleanup(func() {
		<-done
	})

	f.Submit(flatFrame(0x30))
	img := waitForImage(t, f, first)
	assert.True(t, img.RGBAAt(Width/2, Height/2+1).G > 0)
	// The first image is free again, but the GUI does not use it now.
	assert.NotEqual(t, first, img)

	f.Submit(flatFrame(0x0f))
	img2 := waitForImage(t, f, img)
	assert.Equal(t, opaqueBlack, img2.RGBAAt(Width/2, Height/2+1))
}

func TestProcessFiltersOnCaller(t *testing.T) {
	f, err := New(Config{
		Mode: ModeCRT,
	}, defaultColor)
	assert.NoError(t, err)
	t.Cleanup(f.Close)

	first := f.Image()
	f.Process()
	assert.Equal(t, first, f.Image(), "no frame is pending")

	f.Submit(flatFrame(0x30))
	f.Process()
	img := f.Image()
	assert.NotEqual(t, first, img)
	assert.True(t, img.RGBAAt(Width/2, Height/2+1).G > 0)
}

func TestTakeFrameSkipsUsedOutputs(t *testing.T) {
	f, err := New(Config{
		Mode: ModeCRT,
	}, defaultColor)
	assert.NoError(t, err)
	t.Cleanup(f.Close)

	_, ok := f.takeFrame()
	assert.False(t, ok, "no frame is pending")

	for held := range outputBuffers {
		for latest := range outputBuffers {
			if held == latest {
				continue
			}
			f.held = held
			f.latest = latest
			f.Submit(flatFrame(0x30))

			target, ok := f.takeFrame()
			assert.True(t, ok)
			assert.NotEqual(t, held, target)
			assert.NotEqual(t, latest, target)
		}
	}
}

func TestSubmitCopiesFrame(t *testing.T) {
	f, err := New(Config{
		Mode: ModeCRT,
	}, defaultColor)
	assert.NoError(t, err)
	t.Cleanup(f.Close)

	frame := flatFrame(0x30)
	f.Submit(frame)
	frame.Pixels[0] = 0x0f
	assert.Equal(t, uint16(0x30), f.pending.Pixels[0])
}

// benchmarkFrame returns a frame that uses all pixel values and dot phases.
func benchmarkFrame() *screen.Frame {
	frame := &screen.Frame{}
	for index := range frame.Pixels {
		frame.Pixels[index] = uint16(index*7) % screen.PixelValues
	}
	for line := range frame.LinePhases {
		frame.LinePhases[line] = uint8(line % 3)
	}
	return frame
}

// gameFrame returns a frame like a game screen: flat sky with clouds, and ground
// tiles of 8 by 8 pixels with 4 colors.
func gameFrame() *screen.Frame {
	frame := &screen.Frame{}
	tileColors := [4]uint16{0x0f, 0x07, 0x17, 0x27}
	for y := range screen.Height {
		for x := range screen.Width {
			pixel := uint16(0x21) // sky
			switch {
			case y >= 160:
				pixel = tileColors[(x/2+y/2+x/8*y/8)%4]
			case y >= 40 && y < 64 && x%96 < 40:
				pixel = 0x30 // cloud
			}
			frame.Pixels[y*screen.Width+x] = pixel
		}
		frame.LinePhases[y] = uint8(y % 3)
	}
	return frame
}

// BenchmarkStages measures each stage for a full frame on one goroutine.
func BenchmarkStages(b *testing.B) {
	for _, input := range []struct {
		frame *screen.Frame
		name  string
	}{
		{frame: benchmarkFrame(), name: "noise"},
		{frame: gameFrame(), name: "game"},
	} {
		b.Run(input.name, func(b *testing.B) {
			benchmarkStages(b, input.frame)
		})
	}
}

func benchmarkStages(b *testing.B, frame *screen.Frame) {
	b.Helper()
	row := make([]float32, Width*channels)

	for _, svideo := range []bool{true, false} {
		name := "decode/composite"
		if svideo {
			name = "decode/svideo"
		}
		b.Run(name, func(b *testing.B) {
			dec := newNTSCDecoder(newSignalTables(), svideo)
			for b.Loop() {
				for line := range screen.Height {
					pixels := frame.Pixels[line*screen.Width : (line+1)*screen.Width]
					dec.decodeLine(pixels, frame.LinePhases[line], row)
				}
			}
		})
	}

	b.Run("expand", func(b *testing.B) {
		colors := newExpandTable(linearColors(defaultColor))
		for b.Loop() {
			for line := range screen.Height {
				expandPixels(colors, frame.Pixels[line*screen.Width:(line+1)*screen.Width], row)
			}
		}
	})

	for _, mode := range []Mode{ModeCRT, ModeComposite} {
		b.Run("compose/"+mode.String(), func(b *testing.B) {
			lines := stageOneRows(b, frame, mode)
			var dst [Scale][]uint8
			for subRow := range dst {
				dst[subRow] = make([]uint8, Width*bytesPerPixel)
			}
			for b.Loop() {
				for line := 1; line < screen.Height-1; line++ {
					composeLine([kernelTaps][]float32{lines[line-1], lines[line], lines[line+1]}, dst)
				}
			}
		})
	}
}

func TestCloseStopsWorkers(t *testing.T) {
	f, err := New(Config{
		Mode: ModeComposite,
	}, defaultColor)
	assert.NoError(t, err)

	dst := blackImage()
	f.render(benchmarkFrame(), nil, dst)

	f.Close()
	f.Close() // a second call does nothing
	for _, start := range f.start {
		_, open := <-start
		assert.False(t, open)
	}
}

// stageOneRows returns the linear RGB rows of all lines of a frame.
func stageOneRows(tb testing.TB, frame *screen.Frame, mode Mode) [][]float32 {
	tb.Helper()
	f, err := newFilter(Config{
		Mode: mode,
	}, defaultColor, 1)
	assert.NoError(tb, err)
	tb.Cleanup(f.Close)

	rows := make([][]float32, screen.Height)
	for line := range rows {
		rows[line] = f.convertLine(frame, line, make([]float32, Width*channels))
	}
	return rows
}

func BenchmarkRender(b *testing.B) {
	frame := benchmarkFrame()

	for _, mode := range []Mode{ModeCRT, ModeSVideo, ModeComposite} {
		b.Run(mode.String(), func(b *testing.B) {
			f, err := New(Config{
				Mode: mode,
			}, defaultColor)
			assert.NoError(b, err)
			b.Cleanup(f.Close)
			dst := blackImage()
			for b.Loop() {
				f.render(frame, nil, dst)
			}
		})
	}
}

// movingFrames returns game frames with a sprite area that moves and line phases
// that change from frame to frame, as on the NES.
func movingFrames(count int) []*screen.Frame {
	frames := make([]*screen.Frame, count)
	for index := range frames {
		frame := gameFrame()
		for line := range screen.Height {
			frame.LinePhases[line] = uint8((line + 2*index) % screen.DotPhases)
		}
		for line := 100 + 4*index; line < 132+4*index; line++ {
			for x := 64; x < 96; x++ {
				frame.Pixels[line*screen.Width+x] = 0x16
			}
		}
		frames[index] = frame
	}
	return frames
}

// filteredPixels submits frames to a new synchronous filter, processes the last
// frame, and returns a copy of the output pixels.
func filteredPixels(t *testing.T, config Config, frames ...*screen.Frame) []uint8 {
	t.Helper()
	f, err := NewSynchronous(config, defaultColor)
	assert.NoError(t, err)
	t.Cleanup(f.Close)

	for _, frame := range frames {
		f.Submit(frame)
	}
	f.Process()

	return bytes.Clone(f.Image().Pix)
}

// centerOffset returns the offset of the green byte of a center row pixel in a
// red mask column of the output image.
func centerOffset() int {
	column := Width/2 - Width/2%channels
	row := Height/2 - Height/2%Scale + 1
	return (row*Width+column)*bytesPerPixel + 1
}

// BenchmarkRenderFrameBlending measures Submit and Process of alternating
// frames on one goroutine, so the result is the CPU time of a frame. In the still
// case, only the line phases change, as on the NES. In the moving case, a sprite
// area of 32 lines changes on each frame.
func BenchmarkRenderFrameBlending(b *testing.B) {
	still := [2]*screen.Frame{gameFrame(), gameFrame()}
	moving := [2]*screen.Frame{gameFrame(), gameFrame()}
	for line := range screen.Height {
		still[1].LinePhases[line] = uint8((line + 2) % screen.DotPhases)
		moving[1].LinePhases[line] = still[1].LinePhases[line]
	}
	for line := 100; line < 132; line++ {
		for x := 64; x < 192; x++ {
			moving[1].Pixels[line*screen.Width+x] = 0x16
		}
	}

	for _, mode := range []Mode{ModeCRT, ModeComposite} {
		for _, input := range []struct {
			blend  bool
			frames [2]*screen.Frame
			name   string
		}{
			{blend: false, frames: moving, name: "off"},
			{blend: true, frames: still, name: "still"},
			{blend: true, frames: moving, name: "moving"},
		} {
			b.Run(mode.String()+"/"+input.name, func(b *testing.B) {
				f, err := newFilter(Config{
					FrameBlending: input.blend,
					Mode:          mode,
				}, defaultColor, 1)
				assert.NoError(b, err)
				b.Cleanup(f.Close)

				index := 0
				for b.Loop() {
					f.Submit(input.frames[index])
					f.Process()
					index = 1 - index
				}
			})
		}
	}
}

// BenchmarkSubmitFrameBlending measures the work of the emulator goroutine for
// each frame.
func BenchmarkSubmitFrameBlending(b *testing.B) {
	f, err := NewSynchronous(Config{
		FrameBlending: true,
		Mode:          ModeCRT,
	}, defaultColor)
	assert.NoError(b, err)
	b.Cleanup(f.Close)
	frame := gameFrame()
	for b.Loop() {
		f.Submit(frame)
	}
}

func flatFrame(pixel uint16) *screen.Frame {
	frame := &screen.Frame{}
	for index := range frame.Pixels {
		frame.Pixels[index] = pixel
	}
	return frame
}

// waitForImage waits until the filter publishes an image other than previous.
func waitForImage(t *testing.T, f *Filter, previous *image.RGBA) *image.RGBA {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if img := f.Image(); img != previous {
			return img
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("filter did not publish a new image")
	return nil
}

var defaultPalette = ppu.DefaultDisplayPalette()

var opaqueBlack = color.RGBA{
	A: opaque,
}

// defaultColor returns the default display color, in the index order of the
// display palette: 64 colors for each emphasis value.
func defaultColor(colorIndex, emphasis byte) color.RGBA {
	return defaultPalette[int(emphasis)<<screen.PixelEmphasisShift|int(colorIndex)]
}
