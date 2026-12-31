package ppu

import (
	"testing"

	"github.com/retroenv/nesgoemu/pkg/bus"
	"github.com/retroenv/nesgoemu/pkg/mapper"
	"github.com/retroenv/nesgoemu/pkg/ppu/addressing"
	ppumemory "github.com/retroenv/nesgoemu/pkg/ppu/memory"
	"github.com/retroenv/nesgoemu/pkg/ppu/nametable"
	"github.com/retroenv/nesgoemu/pkg/ppu/screen"
	"github.com/retroenv/retrogolib/arch/system/nes/cartridge"
	"github.com/retroenv/retrogolib/arch/system/nes/register"
	"github.com/retroenv/retrogolib/assert"
)

func TestUnusedNametableReads(t *testing.T) {
	nt := &recordNameTable{}
	p := &PPU{
		addressing: addressing.New(),
		memory:     ppumemory.New(nil, nt, nil),
	}
	var readCycles []int

	for cycle := range 341 {
		before := len(nt.addresses)
		p.renderLine(cycle, false)
		if len(nt.addresses) != before {
			assert.Len(t, nt.addresses, before+1)
			readCycles = append(readCycles, cycle)
		}
	}

	assert.Equal(t, []int{257, 259, 265, 267, 273, 275, 281, 283,
		289, 291, 297, 299, 305, 307, 313, 315, 337, 339}, readCycles)
}

func TestLineCycleTables(t *testing.T) {
	for cycle := range 341 {
		read := cycle == 337 || cycle == 339 ||
			(cycle >= 257 && cycle <= 320 && (cycle%8 == 1 || cycle%8 == 3))
		fetch := (cycle >= 1 && cycle <= 256) || (cycle >= 321 && cycle <= 336)
		update := (fetch && cycle%8 == 0) || read
		assert.Equal(t, read, lineReadCycles[cycle], "read cycle %d", cycle)
		assert.Equal(t, update, lineUpdateCycles[cycle], "update cycle %d", cycle)
	}
}

func TestFirstSpriteFetchMixedAddress(t *testing.T) {
	nt := &recordNameTable{}
	p := &PPU{
		addressing: addressing.New(),
		memory:     ppumemory.New(nil, nt, nil),
	}

	p.addressing.SetAddress(0x21)
	p.addressing.SetAddress(0xA5)
	p.addressing.SetScroll(7 * 8)
	p.addressing.SetTempNameTables(1, 0)

	p.renderLine(257, false)
	p.renderLine(259, false)
	assert.Equal(t, []uint16{0x25A5, 0x25A7}, nt.addresses)
}

// Grayscale changes pixels without changing the palette RAM values.
func TestGrayscalePixelOutput(t *testing.T) {
	system := &bus.Bus{Cartridge: cartridge.New()}
	system.Mapper = mapper.NewMockMapper(system)
	p := New(system)

	for p.renderState.ScanLine() != 0 {
		p.renderState.Tick(p.mask)
	}

	for value := range 64 {
		p.palette.Write(0, byte(value))
		for _, grayscale := range []bool{true, false} {
			p.mask.Grayscale = grayscale
			p.renderState.Tick(p.mask)
			p.renderPixel()
		}

		assert.Equal(t, byte(value), p.palette.Read(0))
	}

	p.screen.FinishRendering()

	for value := range 64 {
		assert.Equal(t, RGB(byte(value&0x30)), p.Image().RGBAAt(value*2, 0))
		assert.Equal(t, RGB(byte(value)), p.Image().RGBAAt(value*2+1, 0))
	}
}

func TestBackgroundPrefetchDrawsFirstTileAtLeftEdge(t *testing.T) {
	cart := cartridge.New()
	for row := range 8 {
		cart.CHR[row] = 0xff
	}

	system := &bus.Bus{
		Cartridge: cart,
		NameTable: nametable.New(cart.Mirror),
	}
	var err error
	system.Mapper, err = mapper.New(system)
	assert.NoError(t, err)
	p := New(system)
	system.PPU = p

	system.NameTable.Write(0x2000, 0)
	system.NameTable.Write(0x2001, 1)
	p.palette.Write(0, 0x0f)
	p.palette.Write(1, 0x30)
	p.Write(register.PPU_SCROLL, 0)
	p.Write(register.PPU_SCROLL, 0)
	p.Write(register.PPU_MASK, 0x0a)
	p.Step(341 * 262 * 2)

	assert.Equal(t, RGB(0x30), p.Image().RGBAAt(0, 0))
	assert.Equal(t, RGB(0x30), p.Image().RGBAAt(7, 0))
	assert.Equal(t, RGB(0x0f), p.Image().RGBAAt(8, 0))
}

type recordNameTable struct {
	bus.NameTable
	addresses []uint16
}

func (nt *recordNameTable) Read(address uint16) byte {
	nt.addresses = append(nt.addresses, address)
	return 0
}

func TestFrameObserverReceivesLinePhases(t *testing.T) {
	p := newTestPPU()
	var frames []screen.Frame
	p.SetFrameObserver(func(frame *screen.Frame) {
		frames = append(frames, *frame)
	})

	// Without rendering, a frame has 262 lines of 341 dots and no skipped dot.
	const dotsPerFrame = 262 * 341
	p.Step(3 * dotsPerFrame)
	assert.Len(t, frames, 3)

	for _, frame := range frames[1:] {
		for line := 1; line < screen.Height; line++ {
			// A line has 341 dots, and 341 modulo 3 is 2.
			want := (frame.LinePhases[line-1] + 2) % screen.DotPhases
			assert.Equal(t, want, frame.LinePhases[line], "line %d", line)
		}
	}

	// A frame has 89342 dots, and 89342 modulo 3 is 2.
	want := (frames[1].LinePhases[0] + 2) % screen.DotPhases
	assert.Equal(t, want, frames[2].LinePhases[0])

	p.SetFrameObserver(nil)
	p.Step(dotsPerFrame)
	assert.Len(t, frames, 3)
}

func TestBackdropPixelValue(t *testing.T) {
	p := newTestPPU()
	p.palette.Write(0, 0x16)
	p.mask.Set(0xa0) // emphasis bits 7 and 5, rendering disabled
	var frame screen.Frame
	p.SetFrameObserver(func(finished *screen.Frame) {
		frame = *finished
	})

	p.Step(2 * 262 * 341)
	assert.Equal(t, screen.PixelValue(0x16, 5), frame.Pixels[100*screen.Width+100])
}

// idleMapper records the PPU address of each clock without a rendering fetch.
type idleMapper struct {
	bus.Mapper

	addresses []uint16
}

func (m *idleMapper) ObserveIdlePPU(address uint16) {
	m.addresses = append(m.addresses, address)
}

// TestIdleObserver checks that the mapper sees each dot while rendering is off,
// and only the dots of the post-render and vertical blank lines while it is on.
func TestIdleObserver(t *testing.T) {
	const (
		dotsPerLine = 341
		dotsInFrame = 262 * dotsPerLine
		idleLines   = 21 // Lines 240 to 260.
	)
	cart := cartridge.New()
	system := &bus.Bus{
		Cartridge: cart,
		NameTable: nametable.New(cart.Mirror),
	}
	board, err := mapper.New(system)
	assert.NoError(t, err)
	m := &idleMapper{Mapper: board}
	system.Mapper = m
	p := New(system)

	p.Write(register.PPU_ADDR, 0x23)
	p.Write(register.PPU_ADDR, 0xC1)
	p.Step(3)
	assert.Equal(t, []uint16{0x23C1, 0x23C1, 0x23C1}, m.addresses)

	for p.renderState.ScanLine() != 0 {
		p.Step(1)
	}
	m.addresses = nil
	p.Write(register.PPU_MASK, 0x18)
	p.Step(dotsInFrame - dotsPerLine)
	assert.Len(t, m.addresses, idleLines*dotsPerLine)
}
