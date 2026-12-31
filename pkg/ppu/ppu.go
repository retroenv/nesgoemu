// Package ppu provides PPU (Picture Processing Unit) functionality.
package ppu

import (
	"fmt"

	"github.com/retroenv/nesgoemu/internal/observer"
	"github.com/retroenv/nesgoemu/internal/stateio"
	"github.com/retroenv/nesgoemu/pkg/bus"
	"github.com/retroenv/nesgoemu/pkg/feature"
	"github.com/retroenv/nesgoemu/pkg/ppu/addressing"
	"github.com/retroenv/nesgoemu/pkg/ppu/control"
	"github.com/retroenv/nesgoemu/pkg/ppu/mask"
	"github.com/retroenv/nesgoemu/pkg/ppu/memory"
	"github.com/retroenv/nesgoemu/pkg/ppu/nmi"
	"github.com/retroenv/nesgoemu/pkg/ppu/openbus"
	"github.com/retroenv/nesgoemu/pkg/ppu/palette"
	"github.com/retroenv/nesgoemu/pkg/ppu/renderstate"
	"github.com/retroenv/nesgoemu/pkg/ppu/screen"
	"github.com/retroenv/nesgoemu/pkg/ppu/sprites"
	"github.com/retroenv/nesgoemu/pkg/ppu/status"
	"github.com/retroenv/nesgoemu/pkg/ppu/tiles"
	"github.com/retroenv/retrogolib/arch/system/nes"
	"github.com/retroenv/retrogolib/arch/system/nes/register"
)

const FPS = 60

// PPU represents the Picture Processing Unit.
type PPU struct {
	bus *bus.Bus

	features *feature.Set

	dataReadBuffer byte
	fineX          uint16

	// openBus is the decay register of the PPU I/O bus.
	// https://www.nesdev.org/wiki/Open_bus_behavior#PPU_open_bus
	openBus *openbus.Register

	addressing     *addressing.Addressing
	control        *control.Control
	displayPalette *DisplayPalette // RGB output conversion, not palette RAM; nil selects the default
	mask           *mask.Mask
	memory         *memory.Memory
	nmi            *nmi.Nmi
	palette        *palette.Palette
	renderState    *renderstate.RenderState
	screen         *screen.Screen
	sprites        *sprites.Sprites
	status         *status.Status
	tiles          *tiles.Tiles

	idleObserver     bus.PPUIdleObserver     // optional mapper hook for PPU cycles without fetches
	registerObserver bus.PPURegisterObserver // optional mapper hook for register writes
	ticker           bus.PPUTicker           // optional mapper hook for each PPU cycle

	chrReadObserver   observer.Group[CHRRead]
	frameObserver     func(*screen.Frame) // optional receiver of each finished picture
	vramWriteObserver VRAMWriteObserver
	writeObserver     func(WriteEvent)

	probe *frameProbe // optional frame capture

	dotPhase uint8 // PPU dot counter modulo screen.DotPhases, for video signal filters
}

// New returns a new PPU.
func New(systemBus *bus.Bus) *PPU {
	p := &PPU{
		bus: systemBus,

		features: feature.NewSet(),
	}
	p.declareFeatures()
	p.reset()
	if timing, ok := systemBus.Mapper.(bus.TimingEnabler); ok {
		timing.EnableBusTiming()
	}

	return p
}

// Palette returns the palette.
func (p *PPU) Palette() bus.Palette {
	return p.palette
}

// SetFrameObserver sets a function that receives the pixel values of each finished
// picture. It runs on the goroutine that steps the PPU. The frame is valid until the
// function returns. A nil function removes the observer.
func (p *PPU) SetFrameObserver(observer func(*screen.Frame)) {
	p.frameObserver = observer
}

// Frame returns the number of completed PPU frame periods.
func (p *PPU) Frame() uint64 {
	return p.renderState.Frame()
}

// OAM returns a copy of primary OAM.
func (p *PPU) OAM() [256]byte {
	return p.sprites.Data()
}

// InspectMemory returns a byte of PPU address space without bus effects.
// Pattern table addresses need a mapper that implements bus.MemoryInspector;
// they report false otherwise. A mapper that implements bus.PPUMemoryInspector
// gives the byte for pattern and nametable addresses. Without it, a nametable
// address returns the mirrored physical nametable memory and ignores the mapper
// hooks. Palette addresses return the palette entry.
func (p *PPU) InspectMemory(address uint16) (byte, bool) {
	address &= nes.PPUAddressMask
	if address < register.PALETTE_START {
		if inspector, ok := p.bus.Mapper.(bus.PPUMemoryInspector); ok {
			return inspector.InspectMemory(address)
		}
	}

	switch {
	case address < nes.PatternTableEndExclusive:
		inspector, ok := p.bus.Mapper.(bus.MemoryInspector)
		if !ok {
			return 0, false
		}

		return inspector.InspectCHR(address), true

	case address < register.PALETTE_START:
		inspector, ok := p.bus.NameTable.(bus.NameTableInspector)
		if !ok {
			return 0, false
		}

		return inspector.InspectNameTable(address), true

	default:
		return p.palette.Read(address), true
	}
}

// Reset clears PPU control state. It keeps the current VRAM address and VBlank state.
// https://www.nesdev.org/wiki/PPU_power_up_state
func (p *PPU) Reset() {
	p.control.Set(0)
	if p.probe != nil {
		p.probeMaskChange(0)
	}

	p.mask.Set(0)

	p.fineX = 0
	p.addressing.Reset()

	p.dataReadBuffer = 0
}

// TransferState transfers stopped PPU state. The system owns the record version.
func (p *PPU) TransferState(archive *stateio.Archive) error {
	if err := archive.Values(&p.dataReadBuffer, &p.fineX); err != nil {
		return fmt.Errorf("transferring ppu state: %w", err)
	}

	if err := archive.Devices(p.features, p.addressing, p.control, p.mask, p.nmi, p.openBus, p.palette, p.renderState, p.screen, p.sprites, p.status, p.tiles); err != nil {
		return fmt.Errorf("transferring ppu state: %w", err)
	}
	return nil
}

func (p *PPU) reset() {
	p.fineX = 0
	p.dataReadBuffer = 0

	p.addressing = addressing.New()
	p.mask = mask.New()
	p.nmi = nmi.New()
	p.openBus = openbus.New()
	p.palette = palette.New()
	p.renderState = renderstate.New()
	p.screen = screen.New()
	p.status = status.New()

	p.memory = memory.New(p.bus.Mapper, p.bus.NameTable, p.palette)
	p.sprites = sprites.New(p.bus.CPU, p.bus.Mapper, p.bus.Memory, p.renderState, p.status)
	p.ticker, _ = p.bus.Mapper.(bus.PPUTicker)
	p.idleObserver, _ = p.bus.Mapper.(bus.PPUIdleObserver)
	p.registerObserver, _ = p.bus.Mapper.(bus.PPURegisterObserver)

	p.tiles = tiles.New(p.addressing, p.memory, p.bus.NameTable)

	p.control = control.New(p.addressing, p.nmi, p.sprites, p.tiles)
	// PPUCTRL powers up as zero: increment by 1 and base nametable $2000.
	// Without this the data port increment is zero until the first $2000 write.
	p.control.Set(0)
}

func (p *PPU) readData() byte {
	address := p.addressing.Address()
	address &= nes.PPUAddressMask
	p.observeCHRRead(address, false)

	// when reading data, the contents of an internal read buffer is returned and the buffer
	// gets updated with the newly read data
	data := p.dataReadBuffer

	if address >= register.PALETTE_START {
		// Palette data reads are unbuffered, $3F00-$3FFF are Palette RAM indexes and mirrors of it.
		// A palette read refreshes bits 5-0 of the decay register with the data and keeps the other bits.
		// https://www.nesdev.org/wiki/Open_bus_behavior#PPU_open_bus
		paletteData := p.memory.Read(address)
		// The PPU also reads the nametable below palette memory into the delayed
		// data buffer.
		// https://www.nesdev.org/wiki/PPU_registers#Reading_palette_RAM
		p.dataReadBuffer = p.memory.Read(address - 0x1000)
		p.openBus.SetBits(0b0011_1111, p.maskPaletteColor(paletteData))
		data = p.openBus.Value()
	} else {
		// A $2007 read returns the contents of the read buffer and refreshes the
		// decay register with the returned value.
		// https://github.com/christopherpow/nes-test-roms/blob/master/ppu_open_bus/readme.txt
		p.dataReadBuffer = p.memory.Read(address)
		p.openBus.Set(data)
	}

	// TODO handle special case of reading during rendering
	p.addressing.Increment(p.control.VRAMIncrement)

	return data
}

// maskPaletteColor selects the gray column without changing palette RAM.
// Apply it to pixels and CPU palette reads when PPUMASK changes.
// https://www.nesdev.org/wiki/PPU_registers#Color_control
func (p *PPU) maskPaletteColor(value byte) byte {
	if p.mask.Grayscale {
		return value & 0x30
	}

	return value & 0x3F
}

// emphasis returns the PPUMASK color emphasis bits 7:5 as a value 0-7.
// https://www.nesdev.org/wiki/PPU_registers#Color_control
func (p *PPU) emphasis() byte {
	return p.mask.Value() >> emphasisShift
}

func (p *PPU) getStatus() byte {
	p.addressing.ClearLatch()

	p.status.SetVerticalBlank(p.nmi.Occurred())
	p.nmi.SetOccurred(false)

	// A status read refreshes bits 7-5 of the decay register with the flags and
	// keeps the other bits.
	// https://www.nesdev.org/wiki/Open_bus_behavior#PPU_open_bus
	p.openBus.SetBits(0b1110_0000, p.status.Value())
	p.markStatusFeatures(p.status.Value())

	return p.openBus.Value()
}
