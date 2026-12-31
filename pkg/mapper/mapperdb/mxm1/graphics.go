package mxm1

import (
	"github.com/retroenv/nesgoemu/pkg/bus"
	"github.com/retroenv/nesgoemu/pkg/feature"
	"github.com/retroenv/nesgoemu/pkg/mapper/mapperbase"
	"github.com/retroenv/retrogolib/arch/system/nes"
	"github.com/retroenv/retrogolib/arch/system/nes/register"
)

// observeFetch runs before data substitution, even while PECK masks the data.
// Only tile-name reads increment nameReads. Attribute and pattern reads update
// the repeated-address detector.
func (m *Mapper) observeFetch(address uint16) bool {
	name := address >= nes.NameTableStart && address < nameTableFetchEnd && address&ntOffsetMask < attributeTableOffset
	if name {
		m.fetch.nameReads++
		if !m.fetch.inFrame && m.fetch.frameStart {
			m.fetch.frameStart = false
			m.fetch.inFrame = true
		}
	}

	m.lines.held = 0 // The bus is not idle.
	m.trackRepeated(address)
	m.fetch.lastAddress = address

	if m.fetch.nameReads == backgroundFetchCount && m.fetch.previousNameReads != backgroundFetchCount {
		// Advance once, when the count reaches the checkpoint. Do not advance
		// on the attribute and pattern reads that follow, while the name count
		// does not change.
		m.verticalPosition++
		if m.isMapper801 {
			m.swizzlePosition801++
			m.lines.restart()
			if m.verticalPosition == nameTableHeight801 {
				m.verticalPosition = 0
			}
		}
	}

	if m.manualScroll == 0 && m.scrollDirty {
		m.MarkFeature(feature.PPURegisterCapture)
		m.verticalPosition = m.ppuRegisters[ppuScrollIndex]
		m.scrollDirty = false
	}

	m.fetch.previousNameReads = byte(m.fetch.nameReads)

	return name
}

// trackRepeated finds three identical consecutive nametable-space reads. The
// two reads at the end of a scanline and the first tile read after them make
// this sequence. The detector does not use a PPU scanline number.
func (m *Mapper) trackRepeated(address uint16) {
	if address < nes.PatternTableEndExclusive || address >= nameTableFetchEnd || address != m.fetch.lastAddress {
		m.fetch.repeatCount = 0
		return
	}

	m.fetch.repeatCount++
	if m.fetch.repeatCount <= 1 {
		return
	}

	m.MarkFeature(feature.PPUBusTiming)
	m.fetch.nameReads = 0
	m.lines.lineCounted = true
	m.countLine()
}

// countLine starts the frame or advances the scanline count. An equal IRQ
// target makes the IRQ pending.
func (m *Mapper) countLine() {
	if !m.fetch.inFrame && !m.fetch.frameStart {
		m.fetch.frameStart = true
		m.scanline = 0
		return
	}

	m.scanline++
	if m.scanline == m.irqTarget {
		m.irqPending = true
		if m.irqEnabled {
			m.SetMapperIRQ(true)
		}
	}
}

func (m *Mapper) readVRAM(address uint16) byte {
	if m.fetch.dummyAttribute && address >= nes.NameTableStart && address < nameTableFetchEnd {
		address = attributeTableBase | address&nameTableSelectMask | address>>4&attributeRowMask | address>>2&fineYMask
	}

	name := m.observeFetch(address)

	y := m.verticalPosition
	mapped := address
	if m.swizzleEnabled && m.isMapper801 {
		y, mapped = m.swizzleAddress801(address, m.swizzlePosition801)
	} else if m.swizzleEnabled {
		// Swizzle coarse Y in the bus address. Keep fine Y separate for
		// descriptors and metatiles. Sprite-mode fallback can keep the
		// original address, so the code keeps both address and mapped.
		y = m.swizzleTable[int(m.swizzlePage)*swizzlePageSize+int(y)]
		mapped = address&scanlineSwizzleKeepMask | uint16(y>>3)<<tileRowShift
	}

	// PECK masks the PPU data pins. A masked name fetch still selects
	// the descriptor for a pattern read after the countdown expires.
	value, handled := m.readBackground(address, mapped, y, name)
	if m.peckCycles != 0 {
		return 0
	}
	if handled {
		return value
	}

	if m.isMapper801 && address < nes.PatternTableEndExclusive {
		return m.fallbackPattern801(address)
	}
	if name || !m.spriteMode {
		return m.mappedVRAM(mapped)
	}
	if !m.spriteSecondSet {
		return m.mappedVRAM(address)
	}

	slot := int(address/chrBankSize) & chrSelectMask

	return readWrapped(m.graphicsMemory(m.chrRAM[slot]), int(m.chrBanks[slot])*chrBankSize+patternPageSize+int(address&chrOffsetMask), 0)
}

// readBackground gives metatiles priority over descriptors. A name read latches
// the tile context. The next three reads give the attribute byte and two plane
// bytes. A false result lets readVRAM use the ordinary or sprite fallback
// mapping.
func (m *Mapper) readBackground(address, mapped uint16, y byte, name bool) (byte, bool) {
	if (m.fetch.nameReads+fetchPhaseOffset)%fetchPhaseCount >= backgroundFetchCount {
		return 0, false
	}

	if m.metatileEnabled {
		if name {
			m.fetchMetatile(mapped, y&fineYMask)
			return 0, true
		}
		if m.fetch.metatileFetchesLeft != 0 {
			m.fetch.metatileFetchesLeft--
			return [postNameFetchCount]byte{m.fetch.metatileHigh, m.fetch.metatileLow, m.fetch.metatilePalette}[m.fetch.metatileFetchesLeft], true
		}
	}

	if m.descriptor.enabled {
		return m.readDescriptor(address, mapped, y, name)
	}

	return 0, false
}

func (m *Mapper) readDescriptor(address, mapped uint16, y byte, name bool) (byte, bool) {
	if name {
		// Capture the nametable, tile offset, and fine Y once. Later PPU
		// pattern addresses do not contain enough information to find them
		// again.
		m.fetch.descriptorFetchesLeft = postNameFetchCount
		m.fetch.tileTable = nametableSlot(mapped)
		m.fetch.tileOffset = mapped & ntOffsetMask
		m.fetch.tileFineY = y & fineYMask

		if m.nametable.enabled && m.ntRAM[m.fetch.tileTable] {
			return readWrapped(m.ram, int(m.nametable.banks[m.fetch.tileTable])*ntBankSize+int(m.fetch.tileOffset), 0), true
		}

		return m.mappedVRAM(mapped), true
	}

	if m.fetch.descriptorFetchesLeft == 0 {
		return 0, false
	}

	m.fetch.descriptorFetchesLeft--
	if m.fetch.descriptorFetchesLeft == postNameFetchCount-1 && (m.isMapper801 || m.attributeMode != attributeModePatternOnly) {
		return m.fetchAttribute(y), true
	}

	return m.fetchPattern(address), true
}

// graphicsMemory returns the source of pattern, descriptor, and nametable data.
func (m *Mapper) graphicsMemory(ram bool) []byte {
	if ram {
		return m.ram
	}

	return m.chrROM
}

func (m *Mapper) graphicsWindow(bank uint16, bankSize int, ram bool) window {
	return window{
		data:     m.graphicsMemory(ram),
		offset:   int(bank) * bankSize,
		writable: ram,
	}
}

func (m *Mapper) descriptorByte(offset int) byte {
	return readWrapped(m.graphicsMemory(m.descriptorRAM[m.fetch.tileTable]), offset, 0)
}

func (m *Mapper) fetchAttribute(y byte) byte {
	// "8x1 attributes" change the palette choice on each pixel row of an 8x8
	// tile. The tile size stays 8x8. The author of MXM explains this here:
	// https://forums.nesdev.org/viewtopic.php?p=276887
	base := descriptorOffset(m.descriptor.banks[m.fetch.tileTable], m.fetch.tileOffset)
	var palette byte

	switch m.attributeMode {
	case attributeModeTile, attributeModeFineY, attributeModePatternOnly:
		if m.attributeMode == attributeModeFineY {
			base += int(m.fetch.tileFineY) * descriptorBankSize
		}

		value := m.descriptorByte(base)
		palette = value >> 6
		if m.wideBanks && m.secondSet {
			palette = value >> 4 & paletteNumberMask
		}

	case attributeModePackedRows:
		// Two extra bytes store eight row palettes, with four two-bit values
		// in each byte. Select the byte with Y/4. Then extract the palette,
		// from the high bits to the low bits.
		if m.isMapper801 {
			// Mapper 801 uses the latched row for both selections.
			y = m.fetch.tileFineY
		}

		value := m.descriptorByte(base + descriptorBankSize + int((y&fineYMask)>>2))
		palette = value >> uint(6-2*(y&packedRowMask)) & paletteNumberMask
	}

	return mapperbase.RepeatAttributePalette(palette)
}

func (m *Mapper) fetchPattern(address uint16) byte {
	base := descriptorOffset(m.descriptor.banks[m.fetch.tileTable], m.fetch.tileOffset)
	if m.isMapper801 && m.attributeMode == attributeModeFineY {
		base += int(m.fetch.tileFineY) * descriptorBankSize
	}

	descriptor := uint16(m.descriptorByte(base))<<8 | uint16(m.descriptorByte(base+1))

	if m.swizzleEnabled {
		address = address&patternFineYKeepMask | uint16(m.fetch.tileFineY)
	}

	// The descriptor gives the large bank number. The PPU gives the tile and
	// row offset in that bank. Wide mode doubles the bank stride. The
	// second-set selector then selects the lower or upper 4 KiB half.
	bank := descriptor & descriptorBankMask
	if m.isMapper801 {
		bank = m.descriptorBank801(bank)
	}

	offset := int(bank) * patternPageSize
	if m.wideBanks {
		offset *= 2
		if m.secondSet {
			offset += patternPageSize
		}
	}

	if m.isMapper801 {
		offset &= chrAddressMask801
	}

	return readWrapped(m.graphicsMemory(m.patternRAM[m.fetch.tileTable]), offset+int(address&patternPageMask), 0)
}

func (m *Mapper) ramByte(offset int) byte {
	if offset >= len(m.ram) {
		return 0
	}

	return m.ram[offset]
}

func (m *Mapper) mappedVRAM(address uint16) byte {
	if address < nes.PatternTableEndExclusive {
		w := m.ppuWindows[address/chrBankSize]
		return readWrapped(w.data, w.offset+int(address&chrOffsetMask), byte(address))
	}

	if address < register.PALETTE_START {
		w := m.ntWindows[nametableSlot(address)]
		if w.data != nil {
			return readWrapped(w.data, w.offset+int(address&ntOffsetMask), byte(address))
		}
		if inspector, ok := m.NameTableMemory().(bus.NameTableInspector); ok {
			return inspector.InspectNameTable(address)
		}
	}

	return byte(address)
}

// writeVRAM writes a pattern table byte, or any byte below the palette in
// extended-NT mode.
func (m *Mapper) writeVRAM(address uint16, value byte) {
	if m.isMapper801 {
		return // The FPGA has no write path from the PPU to cartridge memory.
	}

	if m.nametable.enabled {
		// In extended-NT mode, PPUDATA uploads ignore the CHR and NT read
		// mappings. The raw PPU address is the low 16 bits of the WorkRam
		// destination. Registers $5092 and $5093 give the high segment number.
		offset := int(m.writeBank)<<writeBankShift | int(address)
		if offset < len(m.ram) {
			m.MarkFeature(feature.PPUWriteBanking)
			m.ram[offset] = value
		}

		return
	}

	w := m.ppuWindows[address/chrBankSize]
	if w.writable {
		writeWrapped(w.data, w.offset+int(address&chrOffsetMask), value)
	}
}
