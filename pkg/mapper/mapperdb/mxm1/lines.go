package mxm1

import "github.com/retroenv/retrogolib/arch/system/nes"

// The FPGA does not count PPU reads to find a scanline. It measures how long the
// PPU address stays on the tile names of a nametable. It does not look at the
// read signal. A tile fetch is too short. The two reads at the start of the
// sprite fetches are long enough. They advance the swizzle position and start two
// time windows. The reads at the end of the scanline are in the second window.
// They advance the scanline count.
//
// On mapper 801, readVRAM finds the same two events in the fetch
// sequence. In blanking, the PPU keeps its VRAM address on the bus. If this is
// the address of a tile name, or of the palette, the windows repeat and the FPGA
// counts lines that the PPU does not draw. Hover Boots writes palette data below
// its status bar, thus its floor depends on this. The developers made the counter
// "more robust" after this release, so a later mapper can count differently.
//
// The FPGA uses its 50 MHz clock. These constants are the nearest PPU dots.
const (
	heldDots       = 3    // 24 clocks.
	lineWindowDots = 61   // 568 clocks from the position event.
	linePeriodDots = 104  // 568 + 400 clocks.
	blankDots      = 7001 // 65,200 clocks after a read of the NMI vector.

	// The position event of readVRAM comes at the start of the first read.
	positionEventDots801 = 2

	// lineCountLimit801 is the last value of the $5116 readback.
	lineCountLimit801 = 240
)

type lineEvent byte

const (
	noLineEvent lineEvent = iota
	positionEvent
	countEvent
)

// lineTimer counts PPU dots.
type lineTimer struct {
	blank       int // Dots left in which the FPGA counts no lines.
	elapsed     int // Dots since the last position event.
	held        int // Dots with a tile-name address on the bus.
	lineCounted bool
}

// restart starts the time windows after a position event of the fetch sequence.
func (t *lineTimer) restart() {
	t.elapsed = -positionEventDots801
	t.lineCounted = false
}

// startVerticalBlank stops the count for the time of the vertical blanking.
func (t *lineTimer) startVerticalBlank() {
	t.blank = blankDots
}

func (t *lineTimer) tick() {
	t.elapsed = min(t.elapsed+1, linePeriodDots)
	t.blank = max(t.blank-1, 0)
}

func (t *lineTimer) valid() bool {
	return t.elapsed >= -positionEventDots801 && t.elapsed <= linePeriodDots &&
		t.held >= 0 && t.held <= heldDots && t.blank >= 0 && t.blank <= blankDots
}

// observe samples the address for one PPU dot. Mapper
// 801 supplies only the idle dots here.
func (t *lineTimer) observe(address uint16) lineEvent {
	if t.blank != 0 || address < nes.NameTableStart || address&ntOffsetMask >= attributeTableOffset {
		t.held = 0
		return noLineEvent
	}

	t.held = min(t.held+1, heldDots)
	if t.held < heldDots {
		return noLineEvent
	}

	switch {
	case t.elapsed >= linePeriodDots:
		t.elapsed = 0
		t.lineCounted = false
		return positionEvent

	case t.elapsed >= lineWindowDots && !t.lineCounted:
		t.lineCounted = true
		return countEvent

	default:
		return noLineEvent
	}
}
