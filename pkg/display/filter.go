// Package display converts PPU frames to display images with a CRT filter.
//
// A Filter has two stages. The first stage makes linear RGB rows from the pixel
// values of a frame. In the S-Video and composite modes, it makes the NTSC signal
// of the NES PPU and decodes it. In the CRT mode, it uses the RGB display colors.
// The second stage adds scanlines and an aperture grille mask and scales the
// picture by Scale.
//
// With Run, the filter has its own goroutine, so the emulation and the GUI renderer
// do not wait for it. With Process, the caller does the work. Each stage divides the
// rows between worker goroutines.
package display

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/retroenv/nesgoemu/pkg/ppu/screen"
)

const (
	// Scale is the size of an output pixel block for each PPU pixel.
	Scale = 3
	// Width is the output image width.
	Width = screen.Width * Scale
	// Height is the output image height.
	Height = screen.Height * Scale

	bytesPerPixel = 4
	opaque        = 0xff

	maxWorkers = 12

	// renderChunk is the number of source lines that a worker renders before it
	// takes the next chunk. Small chunks let fast cores render more chunks than
	// slow cores. Each chunk also converts the line before and after it.
	renderChunk = 8

	// outputBuffers is the number of output images: one shown, one ready to show,
	// and one for the filter to write.
	outputBuffers = 3
)

// Mode selects a display filter.
type Mode uint8

const (
	// ModeNone shows the RGB image without a filter.
	ModeNone Mode = iota
	// ModeCRT adds the CRT stage to the RGB display colors.
	ModeCRT
	// ModeSVideo decodes an NTSC S-Video signal and adds the CRT stage.
	ModeSVideo
	// ModeComposite decodes an NTSC composite signal and adds the CRT stage.
	ModeComposite
)

// modeNames holds the command line name of each mode.
var modeNames = [...]string{
	ModeNone:      "none",
	ModeCRT:       "crt",
	ModeSVideo:    "svideo",
	ModeComposite: "composite",
}

// ErrUnknownMode is returned for a mode name or value that is not known.
var ErrUnknownMode = errors.New("unknown display filter mode")

// ColorFunc returns the RGB display color of a color index and an emphasis value.
type ColorFunc func(colorIndex, emphasis byte) color.RGBA

// workerBuffers holds the buffers of one worker.
type workerBuffers struct {
	rows [kernelTaps][]float32 // linear RGB rows of the line before, the line, and the line after
}

// Filter converts PPU frames to filtered images.
type Filter struct {
	decoder *ntscDecoder // NTSC decoder, signal modes only
	expand  *expandTable // weighted linear display colors, CRT mode only
	workers int

	buffers []workerBuffers // buffers of each worker

	// The worker goroutines live from New to Close. Worker 0 is the goroutine
	// that calls render, so start has an entry for each other worker.
	bandsDone sync.WaitGroup // counts the bands that are not rendered
	closeOnce sync.Once
	jobDst    *image.RGBA     // image of the current render, set before start
	jobFrame  *screen.Frame   // frame of the current render, set before start
	nextChunk atomic.Int32    // index of the next chunk of source lines to render
	start     []chan struct{} // signals a worker to render its band of jobFrame
	stopped   sync.WaitGroup  // counts the worker goroutines that run

	mu       sync.Mutex    // guards held, latest, pending, and received
	pending  *screen.Frame // newest submitted frame
	ready    chan struct{} // signals a pending frame
	received bool          // pending holds a frame that the filter did not read
	working  *screen.Frame // frame that the filter reads

	held    int // output that the GUI shows, or -1
	latest  int // output that is ready to show
	outputs [outputBuffers]*image.RGBA
}

// New returns a filter for a mode. The colors function supplies the display
// colors of the CRT mode. Call Close to stop the worker goroutines.
func New(mode Mode, colors ColorFunc) (*Filter, error) {
	return newFilter(mode, colors, min(runtime.GOMAXPROCS(0), maxWorkers))
}

// NewSynchronous returns a filter that processes frames on the calling goroutine.
// It starts no goroutines, so use Process to filter frames.
func NewSynchronous(mode Mode, colors ColorFunc) (*Filter, error) {
	return newFilter(mode, colors, 1)
}

// Close stops the worker goroutines of the filter. Do not use the filter after
// Close. Call Close after Run returns.
func (f *Filter) Close() {
	f.closeOnce.Do(func() {
		for _, start := range f.start {
			close(start)
		}

		f.stopped.Wait()
	})
}

// String returns the command line name of the mode.
func (m Mode) String() string {
	if int(m) < len(modeNames) {
		return modeNames[m]
	}

	return fmt.Sprintf("Mode(%d)", m)
}

// Submit copies a finished frame for Run or Process. It does not wait for the
// filter. A later frame replaces a frame that the filter did not read.
func (f *Filter) Submit(frame *screen.Frame) {
	f.mu.Lock()
	*f.pending = *frame
	f.received = true
	f.mu.Unlock()

	select {
	case f.ready <- struct{}{}:
	default:
	}
}

// Image returns the newest filtered image. The image stays unchanged until the
// next call of Image. Use it from one goroutine only.
func (f *Filter) Image() *image.RGBA {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.held = f.latest

	return f.outputs[f.latest]
}

// Process filters the newest submitted frame on the calling goroutine. Without a
// new frame, it does nothing. Use either Process or Run for a filter, not both.
func (f *Filter) Process() {
	target, ok := f.takeFrame()
	if !ok {
		return
	}

	f.render(f.working, f.outputs[target])

	f.mu.Lock()
	f.latest = target
	f.mu.Unlock()
}

// Run filters the submitted frames until the context is canceled.
func (f *Filter) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-f.ready:
		}

		f.Process()
	}
}

// render filters a frame into an image of Width by Height pixels. Each worker
// does both stages for a band of source lines, so the linear RGB rows stay in
// the cache of the worker. A worker also converts the line before and the line
// after its band.
func (f *Filter) render(frame *screen.Frame, dst *image.RGBA) {
	f.jobFrame = frame
	f.jobDst = dst
	f.nextChunk.Store(0)
	f.bandsDone.Add(len(f.start))
	for _, start := range f.start {
		start <- struct{}{}
	}

	f.renderBand(0)
	f.bandsDone.Wait()
}

// runWorker renders a band of each frame that render starts, until Close.
func (f *Filter) runWorker(worker int, start <-chan struct{}) {
	defer f.stopped.Done()

	for range start {
		f.renderBand(worker)
		f.bandsDone.Done()
	}
}

// renderBand renders the band of source lines of a worker.
func (f *Filter) renderBand(worker int) {
	for {
		first := int(f.nextChunk.Add(1)-1) * renderChunk
		if first >= screen.Height {
			return
		}
		end := min(first+renderChunk, screen.Height)
		f.renderLines(&f.buffers[worker], f.jobFrame, f.jobDst, first, end)
	}
}

// takeFrame moves the pending frame to the working frame and selects an output
// image that the GUI does not use.
func (f *Filter) takeFrame() (int, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if !f.received {
		return 0, false
	}

	f.pending, f.working = f.working, f.pending
	f.received = false

	for index := range f.outputs {
		if index != f.held && index != f.latest {
			return index, true
		}
	}

	return 0, false // not possible with three outputs
}

// renderLines writes the output rows of source lines first to end-1.
func (f *Filter) renderLines(buffers *workerBuffers, frame *screen.Frame, dst *image.RGBA, first, end int) {
	rows := buffers.rows
	var lines [kernelTaps][]float32
	for tap := range kernelTaps - 1 {
		lines[tap+1] = f.convertLine(frame, first+tap-1, rows[tap+1])
	}

	for line := first; line < end; line++ {
		// The row of the line before two lines is free for the line after.
		spare := rows[0]
		rows[0] = rows[1]
		rows[1] = rows[2]
		rows[2] = spare
		lines[0] = lines[1]
		lines[1] = lines[2]
		lines[2] = f.convertLine(frame, line+1, rows[2])

		var rowPixels [Scale][]uint8
		for subRow := range Scale {
			offset := (line*Scale + subRow) * dst.Stride
			rowPixels[subRow] = dst.Pix[offset : offset+Width*bytesPerPixel]
		}

		composeLine(lines, rowPixels)
	}
}

// convertLine makes the linear RGB row of a source line in row and returns it.
// For a line outside of the picture, it returns blackRow.
func (f *Filter) convertLine(frame *screen.Frame, line int, row []float32) []float32 {
	if line < 0 || line >= screen.Height {
		return blackRow
	}

	pixels := frame.Pixels[line*screen.Width : (line+1)*screen.Width]
	if f.decoder != nil {
		f.decoder.decodeLine(pixels, frame.LinePhases[line], row)
	} else {
		expandPixels(f.expand, pixels, row)
	}

	return row
}

// ParseMode returns the mode of a command line name.
func ParseMode(name string) (Mode, error) {
	for mode, modeName := range modeNames {
		if strings.EqualFold(name, modeName) {
			return Mode(mode), nil
		}
	}

	return ModeNone, fmt.Errorf("%w: %q", ErrUnknownMode, name)
}

// newFilter returns a filter for a mode with a number of workers.
func newFilter(mode Mode, colors ColorFunc, workers int) (*Filter, error) {
	initTables()

	f := &Filter{
		workers: workers,

		pending: &screen.Frame{},
		ready:   make(chan struct{}, 1),
		working: &screen.Frame{},

		held: -1,
	}

	switch mode {
	case ModeCRT:
		f.expand = newExpandTable(linearColors(colors))

	case ModeSVideo, ModeComposite:
		f.decoder = newNTSCDecoder(newSignalTables(), mode == ModeSVideo)

	default:
		return nil, fmt.Errorf("%w: %s", ErrUnknownMode, mode)
	}

	f.buffers = make([]workerBuffers, workers)
	for index := range f.buffers {
		buffers := &f.buffers[index]
		for tap := range buffers.rows {
			buffers.rows[tap] = make([]float32, Width*channels)
		}
	}

	for index := range f.outputs {
		f.outputs[index] = blackImage()
	}

	f.start = make([]chan struct{}, workers-1)
	for index := range f.start {
		start := make(chan struct{})
		f.start[index] = start
		f.stopped.Add(1)

		go f.runWorker(index+1, start)
	}

	return f, nil
}

// linearColors converts the display colors of all pixel values to linear light.
func linearColors(colors ColorFunc) *[screen.PixelValues][channels]float32 {
	table := &[screen.PixelValues][channels]float32{}
	for pixel := range screen.PixelValues {
		colorIndex := byte(pixel) & (1<<screen.PixelEmphasisShift - 1)
		emphasis := byte(pixel >> screen.PixelEmphasisShift)
		rgb := colors(colorIndex, emphasis)
		table[pixel] = [channels]float32{
			linearBytes[rgb.R],
			linearBytes[rgb.G],
			linearBytes[rgb.B],
		}
	}

	return table
}

// blackImage returns an opaque black output image.
func blackImage() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, Width, Height))
	for index := 3; index < len(img.Pix); index += bytesPerPixel {
		img.Pix[index] = opaque
	}

	return img
}
