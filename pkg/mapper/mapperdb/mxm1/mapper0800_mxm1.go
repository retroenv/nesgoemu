package mxm1

import (
	"errors"

	"github.com/retroenv/nesgoemu/pkg/bus"
	"github.com/retroenv/nesgoemu/pkg/feature"
	"github.com/retroenv/nesgoemu/pkg/mapper/mapperbase"
	"github.com/retroenv/retrogolib/arch/system/nes/cartridge"
)

// Offsets in the $5006 state stream do not depend on CPU register addresses.
const (
	statePRGMode        = 0x00
	statePRGSelect      = 0x01
	statePRGBankHigh    = 0x02
	statePRGBankLow     = 0x03
	stateDescriptor     = 0x32
	stateDescriptorHigh = 0x33
	stateDescriptorLow  = 0x34
	stateWide           = 0x50
	stateSpriteMode     = 0x51
	stateSecondPlane    = 0x52
	stateSpritePlane    = 0x53
	stateUnavailable    = 0xff // Unimplemented stream fields return this byte.
)

// features800 are the features of the emulator in the demo package.
var features800 = []feature.ID{
	feature.PRGBanking,
	feature.CHRBanking,
	feature.CHRSourceSelect,
	feature.LowBankMapping,
	feature.AlternateBank,
	feature.GraphicsReadLatch,
	feature.BlockCopy,
	feature.NameTableBanking,
	feature.PPUWriteBanking,
	feature.ExtendedAttributes,
	feature.RowAttributes,
	feature.BGExtendedMode,
	feature.Metatiles,
	feature.MetatileAnimation,
	feature.GraphicsSets,
	feature.SpriteExtendedMode,
	feature.ScanlineRemap,
	feature.ScanlineIRQ,
	feature.PPUBusTiming,
	feature.PPURegisterCapture,
}

// New800 constructs mapper 800, submapper 0. It uses the NES 2.0 RAM sizes
// when the header is available.
func New800(base *mapperbase.Base) (bus.Mapper, error) {
	return newMapper(base, settings{
		features:       features800,
		identification: identification800,
		irqAssertPhase: irqAssertPhase,
		snapshotFormat: "mxm1-v1",
		validateLayout: validateLayout800,

		chrSelectMask:    chrSelectMask,
		manualScrollMask: byteMask,
		patternRAMMask:   descriptorPatternRAM,
		prgBankMask:      prgBankMask,
		swizzlePageMask:  swizzlePageMask,
	})
}

func (m *Mapper) writeCopyRegisters(address uint16, value byte) {
	switch address {
	case regCopySource:
		m.copySource = value & modeMask

	case regCopyDestination:
		m.copyDestination = value & modeMask // The destination stays WorkRam in this build.

	case regCopyFromLow, regCopyFromHigh:
		// The byte order of the copy unit is different from the PRG and CHR
		// bank registers.
		setBankByte(&m.copyFrom, address == regCopyFromHigh, value)

	case regCopyToLow, regCopyToHigh:
		setBankByte(&m.copyTo, address == regCopyToHigh, value)

	case regCopyCount:
		m.copyBlocks(value)
	}
}

// copyBlocks copies 8 KiB blocks at once. The mapper keeps the destination
// selector, but the selector has no effect: all copies go to WorkRam. The copy
// uses no emulated CPU cycles.
func (m *Mapper) copyBlocks(count byte) {
	m.MarkFeature(feature.PRGRAM)

	source := m.prgROM
	switch m.copySource {
	case copySourceRAM, copySourceRAMAlias:
		source = m.ram

	case copySourceCHR:
		source = m.chrROM
	}

	from := int(m.copyFrom) * prgBankSize
	to := int(m.copyTo) * prgBankSize
	size := int(count) * prgBankSize
	if from+size > len(source) || to+size > len(m.ram) {
		return
	}

	m.MarkFeature(feature.BlockCopy)

	// The forward byte loop is necessary. When the ranges overlap, the copy
	// repeats the data.
	for i := range size {
		m.ram[to+i] = source[from+i]
	}
}

// streamValue implements the sparse $5006 snapshot layout. A position is not a
// CPU register address. An unsupported position returns $FF, not open bus.
func (m *Mapper) streamValue(cursor byte) byte {
	switch cursor {
	case statePRGMode:
		return m.prgMode

	case statePRGSelect:
		return m.prgSelect

	case statePRGBankHigh:
		return byte((m.prgBanks[0] & m.prgBankMask) >> 8)

	case statePRGBankLow:
		return byte(m.prgBanks[0])

	case stateDescriptor:
		return m.descriptor.selected

	case stateDescriptorHigh:
		return byte(m.descriptor.banks[0] >> 8)

	case stateDescriptorLow:
		return byte(m.descriptor.banks[0])

	case stateWide:
		return boolByte(m.wideBanks)

	case stateSpriteMode:
		return boolByte(m.spriteMode)

	case stateSecondPlane:
		return boolByte(m.secondPlane)

	case stateSpritePlane:
		return boolByte(m.spriteSecondPlane) * planeSpriteBit

	default:
		return stateUnavailable
	}
}

func validateLayout800(cart *cartridge.Cartridge) error {
	if len(cart.PRG) < prgBankSize || len(cart.PRG)%prgBankSize != 0 {
		return errors.New("MXM-1 requires PRG ROM in 8 KiB banks")
	}
	return nil
}
