package mxm1

import "github.com/retroenv/nesgoemu/pkg/feature"

func (m *Mapper) writeRegister(address uint16, value byte) {
	if m.isMapper801 && m.writeRegister801(address, value) {
		return
	}

	switch address & registerGroupMask {
	case regStateCursor & registerGroupMask:
		if address == regStateCursor {
			m.stateCursor = value
		}

	case regPRGMode:
		m.writeCPURegisters(address, value)

	case regCHRMode:
		m.writePatternRegisters(address, value)

	case regIRQEnable:
		m.writeIRQRegisters(address, value)

	case regDescriptorMode:
		m.writeDescriptorRegisters(address, value)

	case regNametableMode:
		m.writeNametableRegisters(address, value)

	case regGraphicsSetMode, regWriteBankGroup:
		m.writeGraphicsSetRegisters(address, value)

	case regCopyGroup:
		m.writeCopyRegisters(address, value)

	case regMetatileMode:
		m.writeMetatileRegisters(address, value)

	case regSwizzleMode:
		m.writeSwizzleRegisters(address, value)
	}
}

func (m *Mapper) writeCPURegisters(address uint16, value byte) {
	switch address {
	case regPRGMode:
		m.prgMode = value & modeMask

	case regPRGSelect:
		// The register file changes at once. Only a write to a bank byte
		// rebuilds the memory window.
		m.prgSelect = value & prgSelectMask
		m.prgFlags[m.prgSelect] = value & prgFlagsMask

	case regPRGBankHigh, regPRGBankLow:
		m.writePRGBank(address == regPRGBankHigh, value)

	case regAlternateMode:
		if enabled := value&controlEnable != 0; enabled != m.altEnabled {
			if enabled {
				m.MarkFeature(feature.AlternateBank)
			}

			m.altEnabled = enabled
			m.mapAlternateCPU()
		}

	case regAlternateRAM:
		m.altRAM = value&bankSourceRAM != 0

	case regAlternateHigh, regAlternateLow:
		setBankByte(&m.altBank, address == regAlternateHigh, value)
		if m.altEnabled {
			m.mapAlternateCPU()
		}
	}
}

func (m *Mapper) writePRGBank(high bool, value byte) {
	m.MarkFeature(feature.PRGBanking)
	if m.prgSelect == 0 {
		m.MarkFeature(feature.LowBankMapping)
	}

	setBankByte(&m.prgBanks[m.prgSelect], high, value)
	m.mapSelectedCPU()
}

func (m *Mapper) writePatternRegisters(address uint16, value byte) {
	switch address {
	case regCHRMode:
		m.chrMode = value & modeMask

	case regCHRSelect:
		m.MarkFeature(feature.CHRSourceSelect)
		m.chrSelect = value & chrSelectMask
		m.chrRAM[m.chrSelect] = value&bankSourceRAM != 0

	case regCHRBankHigh, regCHRBankLow:
		m.writeCHRBank(m.chrSelect, address == regCHRBankHigh, value, m.chrRAM[m.chrSelect])
	}
}

func (m *Mapper) writeCHRBank(slot byte, high bool, value byte, ram bool) {
	m.MarkFeature(feature.CHRBanking)
	setBankByte(&m.chrBanks[slot], high, value)
	m.ppuWindows[slot] = m.graphicsWindow(m.chrBanks[slot], chrBankSize, ram)
}

func (m *Mapper) writeIRQRegisters(address uint16, value byte) {
	switch address {
	case regIRQEnable:
		m.MarkFeature(feature.ScanlineIRQ)
		m.irqEnabled = value&controlEnable != 0
		m.SetMapperIRQ(m.irqEnabled && m.irqPending)

	case regIRQTarget:
		m.irqTarget = value

	case regIRQData:
		// Only the demo emulator stores this byte in the Former Dawn releases.
		if !m.isMapper801 {
			m.irqData = value
		}
	}
}

func (m *Mapper) writeDescriptorRegisters(address uint16, value byte) {
	m.descriptor.write(address, value)
	switch address {
	case regDescriptorMode:
		m.attributeMode = value & modeMask
		m.markGraphicsModes()

	case regDescriptorSelect:
		m.descriptorRAM[m.descriptor.selected] = value&bankSourceRAM != 0
		m.patternRAM[m.descriptor.selected] = value&m.patternRAMMask != 0

	case regManualScroll:
		m.manualScroll = value & m.manualScrollMask

	case regVerticalPosition:
		m.verticalPosition = value
	}
}

func (m *Mapper) writeNametableRegisters(address uint16, value byte) {
	m.nametable.write(address, value)
	switch address {
	case regNametableMode:
		m.ntMode = value & modeMask
		if !m.nametable.enabled {
			// Empty windows use the ordinary mirrored nametables of the PPU.
			m.ntWindows = [ntWindowCount]window{}
		}

	case regNametableSelect:
		m.ntRAM[m.nametable.selected] = value&bankSourceRAM != 0

	case regNametableHigh, regNametableLow:
		m.MarkFeature(feature.NameTableBanking)
		slot := int(m.nametable.selected)
		if m.nametable.enabled {
			m.ntWindows[slot] = m.graphicsWindow(m.nametable.banks[slot], ntBankSize, m.ntRAM[slot])
		}
	}
}

func (m *Mapper) writeGraphicsSetRegisters(address uint16, value byte) {
	switch address {
	case regGraphicsSetMode:
		// Background mode makes a descriptor bank two 4 KiB halves wide.
		// Sprite mode makes fallback reads use the original PPU address.
		m.wideBanks = value&graphicsSetBackground != 0
		m.spriteMode = value&graphicsSetSprite != 0
		m.markGraphicsModes()

	case regGraphicsSetSelect:
		// The background bit selects the other half and palette pair. The
		// sprite bit adds 4 KiB to fallback pattern reads. The bits are
		// independent.
		m.secondSet = value&graphicsSetBackground != 0
		m.spriteSecondSet = value&graphicsSetSprite != 0

	case regPECK:
		m.peckCycles = value

	case regWriteBankHigh, regWriteBankLow:
		setBankByte(&m.writeBank, address == regWriteBankHigh, value)
	}
}

func (m *Mapper) writeSwizzleRegisters(address uint16, value byte) {
	switch address {
	case regSwizzleMode:
		// Enable and disable do not reset the upload cursor. Only a read of
		// this address resets it (see readRegister).
		m.swizzleEnabled = value&controlEnable != 0
		m.markGraphicsModes()

	case regSwizzleData:
		// The demo uploads the table in order from the start. The cursor does
		// not wrap at page ends. At the end of the table, mapper 800 ignores
		// more writes and mapper 801 starts again.
		if m.isMapper801 {
			m.swizzleCursor %= swizzleTableSize
		}

		if int(m.swizzleCursor) < len(m.swizzleTable) {
			m.swizzleTable[m.swizzleCursor] = value
		}

		m.swizzleCursor++

	case regSwizzlePage:
		m.swizzlePage = value & m.swizzlePageMask
	}
}

// markGraphicsModes marks the background and sprite modes that the register
// values enable. A metatile ID selects the palette for each pixel row, so
// metatile mode also gives 8x1 attributes. In attribute mode 3, the attribute
// fetch reads pattern data, so this mode gives no attributes.
func (m *Mapper) markGraphicsModes() {
	descriptorAttributes := m.descriptor.enabled && m.attributeMode != attributeModePatternOnly
	rowAttributes := m.descriptor.enabled &&
		(m.attributeMode == attributeModeFineY || m.attributeMode == attributeModePackedRows)

	if m.descriptor.enabled || m.metatileEnabled {
		m.MarkFeature(feature.BGExtendedMode)
		if m.wideBanks {
			m.MarkFeature(feature.GraphicsSets)
		}
	}

	if descriptorAttributes || m.metatileEnabled {
		m.MarkFeature(feature.ExtendedAttributes)
	}

	if rowAttributes || m.metatileEnabled {
		m.MarkFeature(feature.RowAttributes)
	}

	if m.metatileEnabled {
		m.MarkFeature(feature.Metatiles)
	}

	if m.spriteMode {
		m.MarkFeature(feature.SpriteExtendedMode)
	}

	if m.swizzleEnabled {
		m.MarkFeature(feature.ScanlineSwizzle)
	}
}

func (m *Mapper) readRegister(address uint16) byte {
	if value, ok := readIdentification(address, m.identification); ok {
		return value
	}
	if m.isMapper801 {
		return m.readRegister801(address)
	}

	if address >= regPRGReadback && address <= regPRGReadbackEnd {
		return m.readPRGBankRecord(address)
	}

	switch address {
	case regStateData:
		cursor := m.stateCursor
		m.stateCursor++
		return m.stateByte(cursor)

	case regStateCursor:
		return m.stateCursor

	case regPRGSelection:
		return m.prgSelect | m.prgFlags[m.prgSelect]

	case regIRQAcknowledge:
		return m.acknowledgeIRQ()

	case regGraphicsLatch:
		return m.readLatch

	case regSwizzleMode:
		m.swizzleCursor = 0
		return boolByte(m.swizzleEnabled)

	case regScanline:
		return m.scanline
	}

	return m.OpenBus()
}

// acknowledgeIRQ returns PICC and clears the pending IRQ on a read of $5033.
// Inspection tools do not read registers, so they cannot clear the IRQ by
// accident.
func (m *Mapper) acknowledgeIRQ() byte {
	m.irqPending = false
	m.SetMapperIRQ(false)
	return m.picc
}

// readPRGBankRecord returns one byte of a PRG window's readback record.
func (m *Mapper) readPRGBankRecord(address uint16) byte {
	offset := address - regPRGReadback
	slot := offset / prgReadbackStride
	switch offset % prgReadbackStride {
	case 0:
		return byte(slot) | m.prgFlags[slot]

	case 1:
		return byte(m.prgBanks[slot] >> 8)

	default:
		return byte(m.prgBanks[slot])
	}
}

func readIdentification(address uint16, identification string) (byte, bool) {
	offset := int(address) - regIdentification
	if offset < 0 || offset >= len(identification) {
		return 0, false
	}

	return identification[offset], true
}

func setBankByte(bank *uint16, high bool, value byte) {
	if high {
		*bank = *bank&byteMask | uint16(value)<<8
	} else {
		*bank = *bank&bankHighMask | uint16(value)
	}
}

func boolByte(value bool) byte {
	if value {
		return 1
	}

	return 0
}
