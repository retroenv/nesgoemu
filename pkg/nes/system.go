// Package nes contains the main emulator system.
package nes

import (
	"context"
	"errors"
	"fmt"
	"image"
	"sync"
	"sync/atomic"
	"time"

	"github.com/retroenv/nesgoemu/pkg/apu"
	"github.com/retroenv/nesgoemu/pkg/bus"
	"github.com/retroenv/nesgoemu/pkg/display"
	"github.com/retroenv/nesgoemu/pkg/memory"
	"github.com/retroenv/nesgoemu/pkg/ppu"
	"github.com/retroenv/nesgoemu/pkg/ppu/screen"
	"github.com/retroenv/retrogolib/arch/cpu/cpu6502"
	"github.com/retroenv/retrogolib/arch/system/nes/cartridge"
	"github.com/retroenv/retrogolib/gui"
	"github.com/retroenv/retrogolib/renderer"
)

// System implements a NES system.
type System struct {
	opts    *Options
	storage batteryStorage

	apu    *apu.APU
	dma    dmaController
	memory *memory.Memory

	*cpu6502.CPU
	Bus *bus.Bus

	dimensions gui.Dimensions
	filter     *display.Filter // Display filter of the GUI, nil without a filter.
	guiInfo    *renderer.Info  // Renderer of the started GUI, nil without GUI.

	audioReady atomic.Bool    // Playback starts after the initial sample buffer is ready.
	audioInfo  *renderer.Info // Renderer of the started audio output, nil without audio.

	hookMu       sync.Mutex              // Guards the modification of the hook set.
	hooks        atomic.Pointer[hookSet] // Runtime hooks, nil when none are installed.
	hookSeq      uint64                  // Allocates runtime hook identifiers.
	cpuPreHook   cpu6502.PreExecutionHook
	cpuStackHook cpu6502.StackEventHook

	dmaReadActive bool
	readCycle     cpu6502.BusCycle

	frameBoundary bool
}

// StepResult reports the time advanced by one system step.
type StepResult struct {
	CPUCycles           uint64
	Frame               uint64
	FrameCompleted      bool
	InstructionExecuted bool
}

// NewSystem creates a new NES system.
func NewSystem(opts *Options) (*System, error) {
	if opts == nil {
		opts = &Options{}
	}

	cart := opts.cartridge
	if cart == nil {
		cart = cartridge.New()
	}

	systemBus, systemMemory, mem, err := initializeDevices(cart, opts.openMedia)
	if err != nil {
		return nil, err
	}

	systemMemory.SetPrintfTarget(opts.printfTarget)

	sys := &System{
		opts:    opts,
		storage: diskBatteryStorage{files: osBatteryFiles{}},

		memory: systemMemory,

		Bus: systemBus,

		dimensions: gui.Dimensions{
			ScaleFactor: 2.0,
			Height:      screen.Height,
			Width:       screen.Width,
		},
	}

	if err := sys.loadBattery(); err != nil {
		return nil, err
	}

	if err := sys.initializeCPU(mem); err != nil {
		return nil, err
	}

	systemBus.DMA = &sys.dma

	sys.apu = apu.New(systemBus)
	systemBus.APU = sys.apu
	video := ppu.New(systemBus)
	if opts.displayPalette != nil {
		video.SetDisplayPalette(*opts.displayPalette)
	}

	systemBus.PPU = video
	sys.clockComponents(sys.CPU.Cycles())

	return sys, nil
}

// Image returns the emulator screen to show. With a display filter, it returns
// the newest filtered image.
func (sys *System) Image() *image.RGBA {
	if sys.filter != nil {
		return sys.filter.Image()
	}
	return sys.Bus.PPU.Image()
}

// Dimensions returns the dimensions for the emulator window.
func (sys *System) Dimensions() gui.Dimensions {
	return sys.dimensions
}

// WindowTitle returns the window title to show.
func (sys *System) WindowTitle() string {
	return "nesgoemu"
}

// AtFrameBoundary reports whether the last step crossed a PPU frame boundary.
func (sys *System) AtFrameBoundary() bool { return sys.frameBoundary }

// InspectRAM reads internal CPU RAM without emulated bus side effects.
func (sys *System) InspectRAM(address uint16) (byte, bool) {
	return sys.memory.InspectRAM(address)
}

// InspectPPU returns a byte of PPU address space without bus effects. A PPU
// that can peek reads pattern table bytes from CHR-ROM through the mapper
// mapping. It reports false when the board cannot supply the byte.
func (sys *System) InspectPPU(address uint16) (byte, bool) {
	if peeker, ok := sys.Bus.PPU.(ppuPeeker); ok {
		return peeker.PeekVRAM(address)
	}
	inspector, ok := sys.Bus.PPU.(bus.PPUMemoryInspector)
	if !ok {
		return 0, false
	}

	return inspector.InspectMemory(address)
}

// InspectPRGRAM returns a byte of the physical PRG-RAM array without bus
// effects, volatile bytes first. It reports false when the mapper does not
// expose its PRG-RAM or the offset is outside the array.
func (sys *System) InspectPRGRAM(offset int) (byte, bool) {
	inspector, ok := sys.Bus.Mapper.(bus.MemoryInspector)
	if !ok {
		return 0, false
	}

	return inspector.InspectPRGRAM(offset)
}

// InspectOAM returns a copy of primary OAM without changing PPU state.
func (sys *System) InspectOAM() [256]byte {
	return sys.Bus.PPU.OAM()
}

// ObserveCPUWrites replaces the optional CPU bus write observer.
// The emulation goroutine calls it before it applies each write.
// A nil observer disables it.
func (sys *System) ObserveCPUWrites(observer func(memory.WriteEvent)) {
	sys.memory.ObserveWrites(observer)
}

// StepSystem services one interrupt or CPU instruction and clocks the other components.
func (sys *System) StepSystem() (StepResult, error) {
	cyclesBefore := sys.CPU.Cycles()
	frameBefore := sys.Bus.PPU.Frame()

	instructionExecuted := !sys.CPU.Jammed() && !sys.CPU.CheckInterrupts()
	if instructionExecuted || sys.CPU.Jammed() {
		if err := sys.CPU.Step(); err != nil {
			return StepResult{}, fmt.Errorf("executing CPU step at 0x%04x: %w", sys.PC, err)
		}
	}

	if source, ok := sys.Bus.Mapper.(bus.MapperErrorSource); ok {
		if err := source.MapperError(); err != nil {
			return StepResult{}, fmt.Errorf("executing mapper access: %w", err)
		}
	}

	cpuCycles := sys.CPU.Cycles() - cyclesBefore
	frame := sys.Bus.PPU.Frame()
	sys.frameBoundary = frame != frameBefore

	return StepResult{
		CPUCycles:           cpuCycles,
		Frame:               frame,
		FrameCompleted:      frame != frameBefore,
		InstructionExecuted: instructionExecuted,
	}, nil
}

// NTSC NES timing: CPU runs at ~1.789773 MHz, PPU frame is 60.0988 Hz.
const (
	ntscCPUCyclesPerFrame = 29781
	ntscFrameDuration     = time.Second * 1000 / 60099 // ~16.64ms
	maxFrameLag           = 250 * time.Millisecond
)

// runEmulatorSteps runs until cancellation or the given stop address.
func (sys *System) runEmulatorSteps(ctx context.Context, stopAt int) error {
	var state cpuState
	frameCycles := uint64(0)
	nextFrame := time.Now().Add(ntscFrameDuration)

	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}

		if stopAt >= 0 && sys.PC == uint16(stopAt) {
			return nil
		}

		cycles := sys.CPU.Cycles()
		if sys.opts.tracing {
			state.A = sys.CPU.A
			state.X = sys.CPU.X
			state.Y = sys.CPU.Y
			state.SP = sys.CPU.SP
			state.Flags = sys.CPU.GetFlags()
			state.Cycles = cycles
		}

		step, err := sys.StepSystem()
		if err != nil {
			return err
		}

		if sys.opts.tracing && step.InstructionExecuted {
			sys.printTraceStep(state)
		}

		cpuCycles := sys.CPU.Cycles() - cycles

		frameCycles += cpuCycles
		if frameCycles >= ntscCPUCyclesPerFrame {
			frameCycles -= ntscCPUCyclesPerFrame
			if sleep := time.Until(nextFrame); sleep > 0 {
				time.Sleep(sleep)
			}

			nextFrame = nextFrameDeadline(nextFrame, time.Now())
		}
	}
}

func (sys *System) clockComponents(cycles uint64) {
	clockDevices(sys.Bus, cycles)
}

// runRenderer starts the chosen GUI renderer. It stops when the renderer stops,
// the context is cancelled, or the audio playback fails.
func (sys *System) runRenderer(ctx context.Context, opts *Options, guiStarter gui.Initializer,
	audioErrors <-chan error) error {

	render, cleanup, err := guiStarter(sys)
	if err != nil {
		return err
	}

	defer cleanup()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{})
	var cpuError error
	go func() {
		defer close(done)
		sys.apu.StartAudioWorker()
		defer sys.apu.StopAudioWorker()
		cpuError = sys.runEmulatorSteps(ctx, opts.stopAt)
	}()
	defer func() {
		cancel()
		<-done
	}()

	for {
		select {
		case <-done:
			return cpuError
		case <-ctx.Done():
			return nil
		case err := <-audioErrors:
			return err
		default:
		}

		running, err := render()
		if err != nil {
			return err
		}
		if !running {
			return nil
		}

		time.Sleep(time.Second / ppu.FPS)
	}
}

// setupGUI starts the registered GUI renderer and records which renderer started.
func (sys *System) setupGUI(backend gui.Backend) (func() (bool, error), func(), error) {
	render, cleanup, info, err := gui.SetupWithInfo(backend)
	if err != nil {
		return nil, nil, err //nolint:wrapcheck // SetupWithInfo adds the renderer context.
	}

	sys.guiInfo = &info

	return render, cleanup, nil
}

// startDisplayFilter starts the display filter goroutine and sets the GUI dimensions
// to the filter output. The PPU sends each finished frame to the filter. Call the
// returned function after the emulator goroutine stops.
func (sys *System) startDisplayFilter(ctx context.Context, mode display.Mode) (func(), error) {
	device, ok := sys.Bus.PPU.(*ppu.PPU)
	if !ok {
		return nil, errors.New("display filter needs the emulator PPU")
	}

	filter, err := display.New(mode, device.DisplayColor)
	if err != nil {
		return nil, fmt.Errorf("creating display filter: %w", err)
	}

	sys.filter = filter
	sys.dimensions = filterDimensions()
	device.SetFrameObserver(filter.Submit)

	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		filter.Run(ctx)
	}()

	stop := func() {
		cancel()
		<-done
		device.SetFrameObserver(nil)
		filter.Close()
	}

	return stop, nil
}

// clockCPUCycle selects a bus owner, clocks the devices, and completes a DMA
// transfer. A false return value lets the CPU complete its own bus access.
func (sys *System) clockCPUCycle(cycle cpu6502.BusCycle) bool {
	taken := clockDeviceCycle(sys.Bus, sys.apu, &sys.dma, sys.memory, sys.CPU.Cycles(), cycle)
	if !taken {
		if cycle.Write {
			sys.observeBusCycle(cycle)
		} else {
			sys.readCycle = cycle
		}
	}

	return taken
}

func (sys *System) observeMemoryRead(address uint16, value byte, dma bool) {
	sys.dmaReadActive = dma
	defer func() { sys.dmaReadActive = false }()
	cycle := sys.readCycle
	cycle.Address = address
	cycle.Value = value
	cycle.Write = false
	if dma {
		cycle.Kind = cpu6502.BusCycleData
	}

	sys.observeBusCycle(cycle)
}

func (sys *System) initializeCPU(mem *cpu6502.Memory) error {
	opts := sys.opts
	cpuOpts := []cpu6502.Option{
		cpu6502.WithVariant(cpu6502.VariantNES6502),
		cpu6502.WithCycleHook(sys.clockCPUCycle),
	}
	if opts.tracing {
		cpuOpts = append(cpuOpts, cpu6502.WithTracing())
	}

	cpuOpts = append(cpuOpts, opts.cpuOptions...)
	cpu, err := cpu6502.New(mem, cpuOpts...)
	if err != nil {
		return fmt.Errorf("creating CPU: %w", err)
	}

	sys.CPU = cpu
	sys.cpuPreHook = cpu.PreExecutionHook()
	sys.cpuStackHook = cpu.StackEventHook()
	sys.Bus.CPU = sys.CPU
	sys.refreshHooks()
	if opts.traceRing != nil {
		opts.traceRing.setOnChange(sys.refreshHooks)
	}

	return nil
}

type ppuPeeker interface {
	PeekVRAM(uint16) (byte, bool)
}

func initializeMemory(systemBus *bus.Bus) (*memory.Memory, *cpu6502.Memory, error) {
	systemMemory := memory.New(systemBus)
	cpuMemory, err := cpu6502.NewMemory(systemMemory)
	if err != nil {
		return nil, nil, fmt.Errorf("creating memory: %w", err)
	}

	systemBus.Memory = cpuMemory
	systemBus.OpenBus = systemMemory

	return systemMemory, cpuMemory, nil
}

// filterDimensions returns the window dimensions for the display filter output.
func filterDimensions() gui.Dimensions {
	return gui.Dimensions{
		ScaleFactor: 1,

		Height: display.Height,
		Width:  display.Width,
	}
}

// nextFrameDeadline permits catch-up after short scheduling delays. A long
// pause resets the deadline to prevent a large burst after a breakpoint.
func nextFrameDeadline(previous, now time.Time) time.Time {
	next := previous.Add(ntscFrameDuration)
	if now.Sub(next) > maxFrameLag {
		return now.Add(ntscFrameDuration)
	}

	return next
}
