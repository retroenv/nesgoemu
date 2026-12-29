package mxm1

import (
	"github.com/retroenv/nesgoemu/pkg/feature"
	"github.com/retroenv/nesgoemu/pkg/mapper/mapperbase"
)

// These are fixed WorkRam layouts of the metatile fetch engine of the demo.
// They are not CPU or PPU bus addresses. Each nametable cell has eight fine-Y
// entries. Each entry is a big-endian ID that selects predecoded plane and
// palette data.
const (
	metatilePlaneTable     = 0x80000 // Four bytes for each ID: low and high planes for two sets.
	metatilePaletteTable   = 0xb0000 // Two IDs for each byte. Each ID owns two two-bit palettes.
	metatileTable0         = 0xb8000
	metatileTable1         = 0xbc000
	metatileExtraTables    = 0xe4000
	metatileTableSize      = 0x4000
	metatileFallbackTable  = 0xba800 // Used when a table selector is outside the nine entries.
	metatileAnimationTable = 0xc0000 // Replacement IDs, indexed by frame. One lookup only.
	metatileAnimationMask  = 0xc000  // Both high ID bits set means animation indirection.
	metatileIndexMask      = 0x3fff
	metatileRecordSize     = 4
	metatileDefaultStride  = 8
)

// metatileTableBases are the WorkRam offsets of the nine metatile tables. A
// table selector selects one of them.
var metatileTableBases = [...]int{
	metatileTable0,
	metatileTable1,
	metatileExtraTables,
	metatileExtraTables + metatileTableSize,
	metatileExtraTables + 2*metatileTableSize,
	metatileExtraTables + 3*metatileTableSize,
	metatileExtraTables + 4*metatileTableSize,
	metatileExtraTables + 5*metatileTableSize,
	metatileExtraTables + 6*metatileTableSize,
}

func (m *Mapper) fetchMetatile(address uint16, fineY byte) {
	selector := m.metatileTables[nametableSlot(address)]
	base := metatileFallbackTable
	if int(selector) < len(metatileTableBases) {
		base = metatileTableBases[selector]
	}

	// Each 32-column tile row contains eight fine-Y rows of big-endian IDs.
	// A table selector after the nine known tables selects a fixed fallback
	// table. The selector does not wrap.
	cell := descriptorSize * ((int(address&ntOffsetMask)>>tileRowShift)*tileHeight*tilesPerRow + int(fineY)*tilesPerRow + int(address&tileColumnMask))
	id := uint16(m.ramByte(base+cell))<<8 | uint16(m.ramByte(base+cell+1))
	if id&metatileAnimationMask == metatileAnimationMask {
		// Resolve exactly one animation indirection. The replacement is a
		// complete 16-bit final ID. Do not interpret it again.
		m.MarkFeature(feature.MetatileAnimation)
		index := metatileAnimationTable + descriptorSize*(int(m.metatileStride)*int(id&metatileIndexMask)+int(m.metatileFrame))
		id = uint16(m.ramByte(index))<<8 | uint16(m.ramByte(index+1))
	}

	// Each ID owns two pairs of low and high planes. A palette byte holds two
	// IDs: an even ID uses the upper nibble and an odd ID uses the lower
	// nibble. The graphics set selects the two-bit palette in that nibble.
	data := metatilePlaneTable + int(id)*metatileRecordSize
	packed := m.ramByte(metatilePaletteTable + int(id>>1))
	shift := uint(6)

	if id&1 != 0 {
		shift = 2
	}

	if m.wideBanks && m.secondSet {
		data += 2
		shift -= 2
	}

	m.fetch.metatileLow = m.ramByte(data)
	m.fetch.metatileHigh = m.ramByte(data + 1)
	m.fetch.metatilePalette = mapperbase.RepeatAttributePalette(packed >> shift & paletteNumberMask)
	m.fetch.metatileFetchesLeft = postNameFetchCount
}

func (m *Mapper) writeMetatileRegisters(address uint16, value byte) {
	switch address {
	case regMetatileMode:
		m.metatileEnabled = value&controlEnable != 0
		m.markGraphicsModes()

	case regMetatileTable0, regMetatileTable1, regMetatileTable2, regMetatileTable3:
		m.metatileTables[address-regMetatileTable0] = value

	case regMetatileStride:
		m.metatileStride = metatileDefaultStride << (value & modeMask)

	case regMetatileFrame:
		m.metatileFrame = value
	}
}
