package mxm1

import (
	"errors"
	"fmt"

	"github.com/retroenv/nesgoemu/pkg/bus"
	"github.com/retroenv/nesgoemu/pkg/feature"
	"github.com/retroenv/nesgoemu/pkg/mapper/mapperbase"
	"github.com/retroenv/retrogolib/arch/system/nes/cartridge"
)

const (
	reg801PRGBankLow  = 0x5010
	reg801CHRBankHigh = 0x5011
	reg801CHRBankLow  = 0x5013
	reg801PRGBankHigh = 0x5020
	reg801CHRSelect   = 0x5021
	reg801PRGSelect   = 0x5022

	reg801SwizzleOffset   = 0x50e3
	reg801SwizzleRestart  = 0x50e4 // Any value sets the position to zero.
	reg801SwizzleNTFlip   = 0x50e5
	reg801SwizzlePosition = 0x50e6
)

const (
	prgBankHighMask801    = 0x07
	prgBankMask801        = 0x01ff // Only nine bits of the bank register select an address.
	chrBankHighMask801    = 0x3f
	chrSelectMask801      = 0x3f
	descriptorBankMask801 = 0x07ff
)

const (
	swizzlePageMask801      = 0x01
	swizzleStart801         = 80 // Fixed by the FPGA position comparator.
	nameTableHeight801      = 240
	verticalNameTableBit801 = 0x0800

	chrAddressMask801 = 0x7fffff
	maxPRGROM801      = 0x400000
	maxPRGRAM801      = 0x100000

	piccLoad801 = 4 // Mapper 801 PICC reload value.
)

// features801 are the features of the FPGA configuration. It has no block copy,
// no metatiles, no graphics read latch, and no PPU writes to cartridge memory.
var features801 = []feature.ID{
	feature.PRGBanking,
	feature.CHRBanking,
	feature.LowBankMapping,
	feature.AlternateBank,
	feature.NameTableBanking,
	feature.ExtendedAttributes,
	feature.RowAttributes,
	feature.BGExtendedMode,
	feature.GraphicsSets,
	feature.SpriteExtendedMode,
	feature.ScanlineSwizzle,
	feature.ScanlineIRQ,
	feature.PPUBusTiming,
	feature.PPURegisterCapture,
}

// New801 constructs mapper 801, submapper 0.
func New801(base *mapperbase.Base) (bus.Mapper, error) {
	return newMapper(base, settings{
		isMapper801: true,

		features:       features801,
		identification: identification801,
		piccLoad:       piccLoad801,
		snapshotFormat: "mxm1-801-v2",
		validateLayout: validateLayout801,

		chrSelectMask:    chrSelectMask801,
		manualScrollMask: controlEnable,
		prgBankMask:      prgBankMask801,
		swizzlePageMask:  swizzlePageMask801,
	})
}

// ObserveIdlePPU counts lines while the PPU address does not change.
func (m *Mapper) ObserveIdlePPU(address uint16) {
	if !m.isMapper801 {
		return
	}

	switch m.lines.observe(address) {
	case positionEvent:
		m.swizzlePosition801++
	case countEvent:
		m.countLine()
	}
}

// writeRegister801 handles the ports that differ from mapper 800. It reports
// false for the ports that both mappers share.
func (m *Mapper) writeRegister801(address uint16, value byte) bool {
	switch address & registerGroupMask {
	case regStateCursor & registerGroupMask, regWriteBankGroup, regCopyGroup, regMetatileMode:
		// The FPGA does not have these functions of the emulator.
		return true

	default:
		return m.writeBank801(address, value) || m.writeSwizzle801(address, value)
	}
}

func (m *Mapper) writeBank801(address uint16, value byte) bool {
	switch address {
	case reg801PRGSelect:
		m.prgSelect = value & prgSelectMask
		m.prgFlags[m.prgSelect] = value & bankSourceRAM
		m.mapSelectedCPU()

	case reg801PRGBankHigh:
		m.writePRGBank(true, value&prgBankHighMask801)

	case reg801PRGBankLow:
		m.writePRGBank(false, value)

	case reg801CHRSelect:
		m.chrSelect = value & chrSelectMask801

	case reg801CHRBankHigh, reg801CHRBankLow:
		slot := m.chrSelect
		if slot >= chrWindowCount {
			return true
		}

		if address == reg801CHRBankHigh {
			value &= chrBankHighMask801
		}

		m.writeCHRBank(slot, address == reg801CHRBankHigh, value, false)

	case regPRGBankHigh, regCHRBankLow:
		// These addresses have no bank-write function on mapper 801.

	case regAlternateRAM:
		m.altRAM = value&bankSourceRAM != 0
		if m.altEnabled {
			m.mapAlternateCPU()
		}

	case regAlternateHigh:
		m.writeCPURegisters(address, value&controlEnable)

	default:
		return false
	}

	return true
}

func (m *Mapper) writeSwizzle801(address uint16, value byte) bool {
	switch address {
	case reg801SwizzleOffset:
		m.swizzleOffset801 = value

	case reg801SwizzleNTFlip:
		m.swizzleNTFlip801 = value&controlEnable != 0

	case reg801SwizzleRestart:
		m.swizzlePosition801 = 0

	case reg801SwizzlePosition:
		// This port sets the table index. PPUSCROLL sets the ordinary row.
		m.swizzlePosition801 = value

	default:
		return false
	}

	return true
}

// readRegister801 returns the open bus value for each address without a read
// function.
func (m *Mapper) readRegister801(address uint16) byte {
	if value, ok := m.readBankStatus801(address); ok {
		return value
	}

	switch address {
	case regIRQAcknowledge:
		return m.acknowledgeIRQ()

	case regGraphicsLatch:
		return 0

	case regSwizzleMode:
		// The read resets the upload cursor, but it does not return the mode.
		m.swizzleCursor = 0

	case regScanline:
		return m.lineCount801()
	}

	return m.OpenBus()
}

func (m *Mapper) readBankStatus801(address uint16) (byte, bool) {
	switch {
	case address == regPRGReadback:
		return m.prgFlags[0], true

	case address >= regAlternateMode && address <= regPRGReadbackEnd:
		return m.readPRGBankRecord(address), true

	case address == reg801PRGBankHigh:
		return byte(m.prgBanks[0]), true

	case address == regPRGSelection:
		return m.prgSelect | m.prgFlags[m.prgSelect], true

	case address == reg801PRGSelect:
		return byte(m.prgBanks[0] >> 8), true

	default:
		return 0, false
	}
}

// swizzleAddress801 uses pairs of bytes from the table. The second byte and the
// offset select a row. Bit 0 of the first byte can change the nametable.
func (m *Mapper) swizzleAddress801(address uint16, position byte) (byte, uint16) {
	index := 2 * (int(m.swizzlePage)*swizzlePageSize + int(position))
	row := int(m.swizzleTable[index+1]) + int(m.swizzleOffset801)
	table := row/nameTableHeight801&1 != 0
	table = table != (m.swizzleTable[index]&controlEnable != 0)
	table = table != m.swizzleNTFlip801
	if position < swizzleStart801 {
		row = int(position)
	}

	mapped := address & (scanlineSwizzleKeepMask &^ verticalNameTableBit801)
	if table {
		mapped |= verticalNameTableBit801
	}

	row %= nameTableHeight801

	return byte(row), mapped | uint16(row>>3)<<tileRowShift
}

// Mode 3 uses the low descriptor byte for both planes.
func (m *Mapper) descriptorBank801(bank uint16) uint16 {
	if m.attributeMode == attributeModePatternOnly {
		return bank & byteMask
	}

	return bank & descriptorBankMask801
}

// lineCount801 returns the scanline count for the CPU. The first line of a frame
// has the value 1.
func (m *Mapper) lineCount801() byte {
	if !m.fetch.inFrame && !m.fetch.frameStart {
		return 0
	}
	return min(m.scanline, lineCountLimit801-1) + 1
}

// fallbackPattern801 reads a pattern byte that no descriptor supplies. The
// swizzler does not change its address. Sprite mode replaces bit 12 of the CHR address.
func (m *Mapper) fallbackPattern801(address uint16) byte {
	w := m.ppuWindows[address/chrBankSize]
	offset := w.offset + int(address&chrOffsetMask)
	if m.spriteMode {
		offset &^= patternPageSize
		if m.spriteSecondSet {
			offset |= patternPageSize
		}
	}

	return readWrapped(w.data, offset, byte(address))
}

func validateLayout801(cart *cartridge.Cartridge) error {
	if cart.NES2 == nil || cart.Mirror != cartridge.Mirror4 {
		return errors.New("mapper 801 requires an NES 2.0 header with four-screen mirroring")
	}
	if err := mapperbase.ValidatePowerOfTwoSize("PRG ROM", len(cart.PRG), prgWindowCount*prgBankSize, maxPRGROM801); err != nil {
		return fmt.Errorf("checking mapper 801 PRG ROM: %w", err)
	}
	if err := mapperbase.ValidateSize("CHR ROM", len(cart.CHR), chrBankSize, chrAddressMask801+1, chrBankSize); err != nil {
		return fmt.Errorf("checking mapper 801 CHR ROM: %w", err)
	}
	if err := mapperbase.ValidateSize("PRG RAM", mapperbase.PrgRAMSize(cart), 0, maxPRGRAM801, prgBankSize); err != nil {
		return fmt.Errorf("checking mapper 801 PRG RAM: %w", err)
	}
	if err := mapperbase.ValidateSize("CHR RAM", mapperbase.ChrRAMTotal(cart.NES2.RAMSizes), 0, defaultCHRRAM, 1); err != nil {
		return fmt.Errorf("checking mapper 801 CHR RAM: %w", err)
	}
	return nil
}
