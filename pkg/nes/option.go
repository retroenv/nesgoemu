package nes

import (
	"bytes"
	"errors"
	"io"
	"os"

	"github.com/retroenv/nesgoemu/pkg/bus"
	"github.com/retroenv/nesgoemu/pkg/display"
	"github.com/retroenv/nesgoemu/pkg/ppu"
	"github.com/retroenv/retrogolib/app/log"
	"github.com/retroenv/retrogolib/arch/cpu/cpu6502"
	"github.com/retroenv/retrogolib/arch/system/nes/cartridge"
)

// ErrFrameBlendingWithoutFilter is returned when frame blending is selected
// without a display filter.
var ErrFrameBlendingWithoutFilter = errors.New("frame blending needs a display filter")

// Options contains options for the nesgoemu system.
type Options struct {
	cartridge *cartridge.Cartridge
	openMedia bus.CartridgeMediaOpener

	batteryData []byte
	savePath    string

	entrypoint int
	stopAt     int

	debug        bool
	debugAddress string

	displayFilter  display.Mode
	displayPalette *ppu.DisplayPalette
	frameBlending  bool
	noAudio        bool
	noGui          bool

	logger *log.Logger

	cpuOptions          []cpu6502.Option
	cpuPreExecutionHook func(*cpu6502.CPU, *cpu6502.Instruction, ...any)

	traceRing     *TraceRing
	tracing       bool
	tracingTarget io.Writer

	summaryFeatures bool
	summaryTarget   io.Writer

	noPrintf     bool
	printfTarget io.Writer
}

// Option defines a Start parameter.
type Option func(*Options)

// NewOptions creates a new options instance from the passed options.
func NewOptions(optionList ...Option) *Options {
	opts := &Options{
		entrypoint: -1,
		stopAt:     -1,
	}
	for _, option := range optionList {
		option(opts)
	}

	if opts.tracing && opts.tracingTarget == nil && opts.traceRing == nil {
		opts.tracingTarget = os.Stdout
	}

	if !opts.noPrintf && opts.printfTarget == nil {
		opts.printfTarget = os.Stderr
	}

	return opts
}

func (opts *Options) runCPUPreExecutionHooks(cpu *cpu6502.CPU, ins *cpu6502.Instruction, params ...any) {
	if opts.cpuPreExecutionHook != nil {
		opts.cpuPreExecutionHook(cpu, ins, params...)
	}
}

// WithCPUOptions passes CPU options to the new system.
func WithCPUOptions(values ...cpu6502.Option) Option {
	return func(options *Options) {
		options.cpuOptions = append(options.cpuOptions, values...)
	}
}

// WithCPUPreExecutionHook sets a hook for each CPU instruction.
// It replaces a previous hook. The tracing hook runs first when tracing is on.
func WithCPUPreExecutionHook(hook func(*cpu6502.CPU, *cpu6502.Instruction, ...any)) Option {
	return func(options *Options) {
		options.cpuPreExecutionHook = hook
	}
}

// WithCartridge sets a cartridge to load.
func WithCartridge(cart *cartridge.Cartridge) func(*Options) {
	return func(options *Options) {
		options.cartridge = cart
	}
}

// WithCartridgeMediaOpener supplies files requested by the cartridge.
// The caller keeps each reader open until the next open request or until the
// system stops using it. The system does not close readers.
func WithCartridgeMediaOpener(open bus.CartridgeMediaOpener) Option {
	return func(opts *Options) { opts.openMedia = open }
}

// WithDebug enables the debugging mode and webserver.
func WithDebug(debugAddress string) func(*Options) {
	return func(options *Options) {
		options.debug = true
		options.debugAddress = debugAddress
	}
}

// WithTracing enables tracing for the program.
func WithTracing() func(*Options) {
	return func(options *Options) {
		options.tracing = true
	}
}

// WithTraceRing captures the trace into a ring buffer instead of a writer. It
// enables CPU tracing with a side-effect-free operand reader.
func WithTraceRing(ring *TraceRing) Option {
	return func(options *Options) {
		options.tracing = true
		options.traceRing = ring
	}
}

// WithTracingTarget set the tracing target io writer.
func WithTracingTarget(target io.Writer) func(*Options) {
	return func(options *Options) {
		options.tracing = true
		options.tracingTarget = target
	}
}

// WithEntrypoint enables tracing for the program.
func WithEntrypoint(address int) func(*Options) {
	return func(options *Options) {
		options.entrypoint = address
	}
}

// WithStopAt stops execution of the program at a specific address.
func WithStopAt(address int) func(*Options) {
	return func(options *Options) {
		options.stopAt = address
	}
}

// WithDisabledGUI disabled the GUI.
func WithDisabledGUI() func(*Options) {
	return func(options *Options) {
		options.noGui = true
	}
}

// WithDisabledAudio disables the audio output.
func WithDisabledAudio() func(*Options) {
	return func(options *Options) {
		options.noAudio = true
	}
}

// WithSavePath selects the cartridge save file. An empty path disables file saves.
func WithSavePath(path string) Option {
	return func(opts *Options) { opts.savePath = path }
}

// WithBatteryData loads initial cartridge save data from memory.
// A non-nil value takes precedence over the save file.
func WithBatteryData(data []byte) Option {
	return func(opts *Options) { opts.batteryData = bytes.Clone(data) }
}

// WithSummaryTarget sets the target for the run summary. A nil target disables the summary.
func WithSummaryTarget(target io.Writer) Option {
	return func(opts *Options) { opts.summaryTarget = target }
}

// WithSummaryFeatures adds the hardware feature lists to the run summary.
func WithSummaryFeatures() Option {
	return func(opts *Options) { opts.summaryFeatures = true }
}

// WithPrintfTarget sets the target for text that the program writes to the
// printf address $401B. The default target is stderr.
func WithPrintfTarget(target io.Writer) Option {
	return func(opts *Options) { opts.printfTarget = target }
}

// WithDisabledPrintf ignores writes to the printf address $401B.
func WithDisabledPrintf() Option {
	return func(opts *Options) { opts.noPrintf = true }
}

// WithLogger sets the logger for the system. A nil logger disables logging.
func WithLogger(logger *log.Logger) Option {
	return func(opts *Options) { opts.logger = logger }
}

// WithDisplayFilter selects the display filter of the GUI. It does not change the
// PPU image that frame captures, the debugger, and the MCP server use.
func WithDisplayFilter(mode display.Mode) Option {
	return func(opts *Options) { opts.displayFilter = mode }
}

// WithFrameBlending shows the mean light of each frame and the frame before it in
// the GUI. It needs a display filter. Like the filter, it does not change the PPU
// image.
func WithFrameBlending() Option {
	return func(opts *Options) { opts.frameBlending = true }
}

// WithDisplayPalette sets the RGB display palette. It does not change palette RAM.
func WithDisplayPalette(palette ppu.DisplayPalette) Option {
	return func(opts *Options) { opts.displayPalette = &palette }
}
