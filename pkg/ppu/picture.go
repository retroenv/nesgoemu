package ppu

import (
	"slices"

	"github.com/retroenv/nesgoemu/pkg/bus"
	"github.com/retroenv/nesgoemu/pkg/ppu/control"
	"github.com/retroenv/nesgoemu/pkg/ppu/nametable"
	"github.com/retroenv/retrogolib/arch/system/nes"
	"github.com/retroenv/retrogolib/arch/system/nes/cartridge"
	"github.com/retroenv/retrogolib/arch/system/nes/register"
)

// Picture is the memory and register state that the PPU uses to draw one
// picture. The state stays the same for the full picture, so it cannot show
// register or bank changes in the middle of a frame. Use it to draw state that
// comes from a different source than the emulator, such as a cartridge.
type Picture struct {
	// NameTables holds the tables at $2000, $2400, $2800 and $2C00, after mirroring.
	NameTables [nes.NameTableCount][nes.NameTableSize]byte
	OAM        [256]byte
	// Palette holds $3F00-$3F1F. The entries $10, $14, $18 and $1C are mirrors
	// of $00, $04, $08 and $0C, and Render ignores them.
	Palette [nes.PaletteSize]byte
	// PatternTables holds the CHR bytes that the mapper shows at $0000-$1FFF.
	PatternTables [nes.PatternTableEndExclusive]byte

	Control byte // PPUCTRL. Render ignores the NMI bit.
	Mask    byte // PPUMASK
	ScrollX byte // First PPUSCROLL write.
	ScrollY byte // Second PPUSCROLL write.
}

// Render draws the picture. The result uses the default display palette. Set
// FrameCapture.Palette before a call of FrameCapture.RGBA to use different colors.
func (s *Picture) Render() *FrameCapture {
	p := s.newPPU()

	// The PPU starts after the visible lines, so its first capture has no picture.
	capture := FrameCapture{Partial: true}
	p.ObserveFrames(func(c *FrameCapture) {
		// The PPU clears the counters of its capture after this call.
		capture = *c
	})
	for capture.Partial {
		p.Step(1)
	}

	return &capture
}

// newPPU returns a PPU at the end of a frame that has the state of the picture.
func (s *Picture) newPPU() *PPU {
	vram := make([]byte, 0, nametable.VramSize)
	for table := range s.NameTables {
		vram = append(vram, s.NameTables[table][:]...)
	}

	nameTable := nametable.New(cartridge.Mirror4)
	nameTable.SetVRAM(vram)

	p := New(&bus.Bus{
		Mapper:    &pictureMapper{patternTables: &s.PatternTables},
		NameTable: nameTable,
	})

	// The base entries come last and replace the values of their mirrors.
	for index, value := range slices.Backward(s.Palette[:]) {
		p.palette.Write(uint16(index), value)
	}

	p.sprites.SetAddress(0)
	for _, value := range s.OAM {
		p.sprites.Write(value)
	}

	// The PPU has no CPU that can receive an NMI.
	p.Write(register.PPU_CTRL, s.Control&^control.CTRL_NMI)
	p.Write(register.PPU_SCROLL, s.ScrollX)
	p.Write(register.PPU_SCROLL, s.ScrollY)
	p.Write(register.PPU_MASK, s.Mask)

	return p
}

// pictureMapper supplies pattern tables that do not change.
type pictureMapper struct {
	patternTables *[nes.PatternTableEndExclusive]byte
}

func (m *pictureMapper) MirrorMode() cartridge.MirrorMode {
	return cartridge.Mirror4
}

func (m *pictureMapper) Read(address uint16) byte {
	return m.patternTables[address]
}

func (m *pictureMapper) State() bus.MapperState {
	return bus.MapperState{}
}

func (m *pictureMapper) Write(uint16, byte) {}
