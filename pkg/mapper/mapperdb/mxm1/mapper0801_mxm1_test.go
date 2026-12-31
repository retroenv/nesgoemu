package mxm1_test

import (
	"encoding/binary"
	"testing"

	"github.com/retroenv/nesgoemu/pkg/bus"
	"github.com/retroenv/nesgoemu/pkg/mapper"
	"github.com/retroenv/nesgoemu/pkg/mapper/internal/mappertest"
	"github.com/retroenv/retrogolib/arch/cpu/cpu6502"
	"github.com/retroenv/retrogolib/arch/system/nes"
	"github.com/retroenv/retrogolib/arch/system/nes/cartridge"
	"github.com/retroenv/retrogolib/assert"
)

const (
	prgBankSize = 0x2000
	chrBankSize = 0x0200

	nametableSize      = 0x0400
	nameTableBase      = 0x2000
	attributeTableBase = 0x23c0
	tilesPerRow        = 32

	patternPageSize  = 0x1000
	tilePatternBytes = 16
	tileHeight       = 8

	descriptorSize     = 2
	descriptorPageSize = 2 * nametableSize

	extendedModeEnable       = 0x80
	attributeModePackedRows  = 2
	attributeModePatternOnly = 3

	reg801PRGBankLow           = 0x5010
	reg801IgnoredPRGWrite      = 0x5012
	reg801PRGSelectionReadback = 0x501c
	reg801PRGBankHigh          = 0x5020
	reg801PRGSelect            = 0x5022

	reg801AlternateEnable  = 0x5014
	reg801AlternateSource  = 0x5015
	reg801AlternateBankLow = 0x5017

	reg801CHRBankHigh     = 0x5011
	reg801CHRBankLow      = 0x5013
	reg801CHRSelect       = 0x5021
	reg801IgnoredCHRWrite = 0x5023

	regDescriptorMode    = 0x5040
	regDescriptorSelect  = 0x5041
	regDescriptorBankLow = 0x5043

	reg801NametableMode    = 0x5050
	reg801NametableSelect  = 0x5051
	reg801NametableBankLow = 0x5053

	reg801SwizzleMode     = 0x50e0
	reg801SwizzleData     = 0x50e1
	reg801SwizzleOffset   = 0x50e3
	reg801SwizzleRestart  = 0x50e4
	reg801SwizzlePosition = 0x50e6

	irqEnable = 0x5030
	irqTarget = 0x5031
	picc      = 0x5033
	peck      = 0x5082
)

// rasterCPU records the IRQ line.
type rasterCPU struct {
	bus.CPU

	active bool
}

func (c *rasterCPU) SetIRQ(active bool) { c.active = active }

func TestMapper801PRGBanks(t *testing.T) {
	const (
		lowWindow       = 0x6000
		windowOffset    = 7
		alternateWindow = 0xc000
		firstPRGSlot    = 1
		ramSource       = 0x80
		bankLow         = 0xfc
		bankHigh        = 7 // Only bit 0 remains in the effective bank.
		ramBank         = 3
		ramData         = 0xa5
		resetVectorLow  = 0x73
	)
	b, cart := newMapper801Bus(t)
	m := b.Mapper
	cart.PRG[0x1fc*prgBankSize+windowOffset] = 0x41
	cart.PRG[0x0fc*prgBankSize+windowOffset] = 0x42
	cart.PRG[len(cart.PRG)-(0x10000-cpu6502.ResetAddress)] = resetVectorLow

	m.Write(reg801PRGSelect, 0)
	m.Write(reg801PRGBankLow, bankLow)
	assert.Equal(t, byte(0x42), m.Read(lowWindow+windowOffset))
	m.Write(reg801PRGBankHigh, bankHigh)
	m.Write(reg801IgnoredPRGWrite, 2)
	assert.Equal(t, byte(0x41), m.Read(lowWindow+windowOffset))
	assert.Equal(t, byte(bankLow), m.Read(reg801PRGBankHigh))
	assert.Equal(t, byte(bankHigh), m.Read(reg801PRGSelect))
	assert.Equal(t, byte(resetVectorLow), m.Read(cpu6502.ResetAddress))

	m.Write(reg801PRGSelect, ramSource|firstPRGSlot)
	m.Write(reg801PRGBankHigh, 0)
	m.Write(reg801PRGBankLow, ramBank)
	m.Write(nes.CodeBaseAddress+windowOffset, ramData)
	assert.Equal(t, byte(ramSource|firstPRGSlot), m.Read(reg801PRGSelectionReadback))
	assert.Equal(t, byte(ramData), m.Read(nes.CodeBaseAddress+windowOffset))
	m.Write(reg801PRGSelect, firstPRGSlot)
	assert.Equal(t, byte(0), m.Read(nes.CodeBaseAddress+windowOffset))
	m.Write(reg801PRGSelect, ramSource|firstPRGSlot)
	assert.Equal(t, byte(ramData), m.Read(nes.CodeBaseAddress+windowOffset))

	m.Write(reg801AlternateEnable, 1)
	m.Write(reg801AlternateBankLow, 1)
	m.Write(reg801AlternateSource, ramSource)
	assert.Equal(t, byte(ramData), m.Read(alternateWindow+windowOffset))
	value, ok := m.(bus.CPUMemoryInspector).InspectCPU(alternateWindow + windowOffset)
	assert.True(t, ok)
	assert.Equal(t, byte(ramData), value)

	m.(bus.MapperResetter).Reset()
	assert.Equal(t, byte(0), m.Read(lowWindow+windowOffset))
	assert.Equal(t, byte(resetVectorLow), m.Read(cpu6502.ResetAddress))
}

func TestMapper801CHRBanks(t *testing.T) {
	const (
		patternSlot  = 8
		windowOffset = 7
		bankLow      = 0x34
	)
	b, cart := newMapper801Bus(t)
	m := b.Mapper
	cart.CHR[0x2134*chrBankSize+windowOffset] = 0xa5
	cart.CHR[windowOffset] = 0x41

	m.Write(reg801CHRSelect, patternSlot)
	m.Write(reg801CHRBankHigh, 0xe1) // The bank high byte uses bits 5 through 0.
	m.Write(reg801CHRBankLow, bankLow)
	m.Write(reg801IgnoredCHRWrite, 0x51)
	m.Write(reg801CHRSelect, patternSlot+16) // This slot is out of range.
	m.Write(reg801CHRBankLow, 0x52)
	assert.Equal(t, byte(0xa5), m.Read(patternSlot*chrBankSize+windowOffset))
	assert.Equal(t, byte(0x41), m.Read((patternSlot+1)*chrBankSize+windowOffset))
}

// Match the CHR addresses in the Hover Boots FPGA position probe.
func TestMapper801SwizzleBoundary(t *testing.T) {
	b, cart := newMapper801Bus(t)
	m := b.Mapper
	enableNametableROM(m)
	m.Write(reg801NametableBankLow, 0x10)
	m.Write(reg801SwizzleMode, 1)
	m.Write(reg801SwizzleOffset, 32)
	cart.CHR[0x4125] = 0x11
	cart.CHR[0x4085] = 0x22

	for _, position := range []byte{77, 78, 79, 80, 81} {
		m.Write(reg801SwizzlePosition, position)
		want := byte(0x11)
		if position >= 80 {
			want = 0x22
		}

		assert.Equal(t, want, b.NameTable.Read(0x2005))
	}
}

func TestMapper801SwizzleFetch(t *testing.T) {
	const (
		sourceRow              = 80
		swizzleTableRow        = 240
		rowOffset              = 6
		wrappedFineY           = 6
		lowerNametable         = 2
		nametableBank          = 1
		descriptorBank         = 1
		tileColumn             = 5
		tileIndex              = 2
		descriptorPatternBank  = 0x123
		lowBytePatternBank     = 0x23
		palette2InAllQuadrants = 0xaa
	)
	b, cart := newMapper801Bus(t)
	m := b.Mapper

	// Row 240 plus 6 wraps to row 6 and selects the lower nametable.
	m.Write(reg801NametableMode, extendedModeEnable)
	m.Write(reg801NametableSelect, lowerNametable)
	m.Write(reg801NametableBankLow, nametableBank)
	cart.CHR[nametableBank*nametableSize+tileColumn] = tileIndex
	m.Write(regDescriptorSelect, lowerNametable)
	m.Write(regDescriptorBankLow, descriptorBank)
	descriptorOffset := descriptorBank*descriptorPageSize + tileColumn*descriptorSize
	binary.BigEndian.PutUint16(cart.CHR[descriptorOffset:], 2<<14|descriptorPatternBank)

	// The source row selects palette 3. The wrapped row selects palette 2.
	packedRowsOffset := descriptorOffset + descriptorPageSize
	cart.CHR[packedRowsOffset] = 0b11_10_01_00   // Rows 0 through 3.
	cart.CHR[packedRowsOffset+1] = 0b00_01_10_11 // Rows 4 through 7.

	patternOffset := tileIndex*tilePatternBytes + wrappedFineY
	cart.CHR[descriptorPatternBank*patternPageSize+patternOffset] = 0x31
	cart.CHR[descriptorPatternBank*patternPageSize+patternOffset+tileHeight] = 0x32
	cart.CHR[lowBytePatternBank*patternPageSize+patternOffset] = 0x33
	cart.CHR[lowBytePatternBank*patternPageSize+patternOffset+tileHeight] = 0x34

	m.Write(reg801SwizzleMode, 1)
	m.Write(reg801SwizzlePosition, sourceRow)
	m.Write(reg801SwizzleOffset, rowOffset)
	uploadSwizzleRow(m, sourceRow, swizzleTableRow)

	const (
		nameAddress      = nameTableBase + 2*tilesPerRow + tileColumn
		lowPlaneAddress  = tileIndex * tilePatternBytes
		highPlaneAddress = lowPlaneAddress + tileHeight
	)
	for _, test := range []struct {
		name            string
		mode, low, high byte
	}{
		{name: "tile attributes", mode: 0, low: 0x31, high: 0x32},
		{name: "packed row attributes", mode: attributeModePackedRows, low: 0x31, high: 0x32},
		{name: "low descriptor byte for patterns", mode: attributeModePatternOnly, low: 0x33, high: 0x34},
	} {
		t.Run(test.name, func(t *testing.T) {
			m.Write(regDescriptorMode, extendedModeEnable|test.mode)
			assert.Equal(t, byte(tileIndex), b.NameTable.Read(nameAddress))
			assert.Equal(t, byte(palette2InAllQuadrants), b.NameTable.Read(attributeTableBase))
			assert.Equal(t, test.low, m.Read(lowPlaneAddress))
			assert.Equal(t, test.high, m.Read(highPlaneAddress))
		})
	}
}

// TestMapper801CountsLinesInBlanking keeps the PPU address on one value while
// rendering is off. The FPGA counts a line every 104 dots for a tile name or
// palette address, and none for a pattern or attribute address.
func TestMapper801CountsLinesInBlanking(t *testing.T) {
	const (
		linePeriod = 104
		lines      = 9
		position   = 100
		scanline   = 0x5116
	)
	for _, test := range []struct {
		name    string
		address uint16
		want    byte
	}{
		{name: "tile name", address: 0x2875, want: lines},
		{name: "palette", address: 0x3f04, want: lines},
		{name: "attribute", address: attributeTableBase},
		{name: "pattern", address: 0x1875},
	} {
		t.Run(test.name, func(t *testing.T) {
			b, cart := newMapper801Bus(t)
			m := b.Mapper
			uploadSwizzleRow(m, position+lines, tileHeight)
			enableNametableROM(m)
			cart.CHR[tilesPerRow] = 0xa5 // The first tile of row 1.
			m.Write(reg801SwizzleMode, 1)
			m.Write(reg801SwizzlePosition, position)

			for range lines * linePeriod {
				m.(bus.PPUTicker).TickPPU(0, 0, false)
				m.(bus.PPUIdleObserver).ObserveIdlePPU(test.address)
			}

			assert.Equal(t, test.want, m.Read(scanline))
			want := byte(0)
			if test.want != 0 {
				want = 0xa5
			}
			assert.Equal(t, want, b.NameTable.Read(nameTableBase))
		})
	}
}

// TestMapper801VerticalBlankCountsNoLines reads the NMI vector. The FPGA then
// counts no lines for the time of the vertical blanking.
func TestMapper801VerticalBlankCountsNoLines(t *testing.T) {
	const (
		blankDots = 20 * 341
		scanline  = 0x5116
	)
	b, _ := newMapper801Bus(t)
	m := b.Mapper
	m.Read(cpu6502.NMIAddress)
	for range blankDots {
		m.(bus.PPUTicker).TickPPU(0, 0, false)
		m.(bus.PPUIdleObserver).ObserveIdlePPU(nameTableBase)
	}
	assert.Equal(t, byte(0), m.Read(scanline))
}

func TestMapper801SwizzleRestart(t *testing.T) {
	b, cart := newMapper801Bus(t)
	m := b.Mapper
	enableNametableROM(m)
	cart.CHR[tilesPerRow] = 0xa5
	m.Write(reg801SwizzleMode, 1)

	m.Write(reg801SwizzlePosition, tileHeight)
	assert.Equal(t, byte(0xa5), b.NameTable.Read(nameTableBase))
	m.Write(reg801SwizzleRestart, tileHeight) // The value has no effect.
	assert.Equal(t, byte(0), b.NameTable.Read(nameTableBase))
}

// TestMapper801IgnoresEmulatorFunctions writes to functions of mapper 800 that
// the FPGA configuration does not have.
func TestMapper801IgnoresEmulatorFunctions(t *testing.T) {
	const (
		ramSource    = 0x80
		firstPRGSlot = 1
		nameAddress  = nameTableBase + 1
	)
	b, cart := newMapper801Bus(t)
	m := b.Mapper
	cart.PRG[0] = 0x11
	cart.CHR[1] = 0x22
	m.Write(reg801PRGSelect, ramSource|firstPRGSlot)
	m.Write(reg801PRGBankLow, 0)

	// Copy one block of PRG ROM to RAM.
	for _, write := range [][2]uint16{{0x50c1, 0}, {0x50c3, 0}, {0x50c5, 0}, {0x50c7, 1}} {
		m.Write(write[0], byte(write[1]))
	}
	assert.Equal(t, byte(0), m.Read(nes.CodeBaseAddress))

	// Write to RAM from the PPU.
	enableNametableROM(m)
	m.Write(0x5093, 0)
	m.Write(0, 0x33)
	assert.Equal(t, byte(0), m.Read(nes.CodeBaseAddress))

	// Enable the metatiles.
	m.Write(0x50d0, 1)
	assert.Equal(t, byte(0x22), b.NameTable.Read(nameAddress))
}

// TestMapper801IRQPhase reads PICC one CPU cycle after the IRQ.
func TestMapper801IRQPhase(t *testing.T) {
	b, _ := newMapper801Bus(t)
	m := b.Mapper
	cpu := &rasterCPU{}
	b.CPU = cpu
	m.Write(irqTarget, 1)
	b.NameTable.Read(nameTableBase + 1)
	for range 4 {
		b.NameTable.Read(nameTableBase)
	}
	b.NameTable.Read(nameTableBase + 1)
	for range 3 {
		b.NameTable.Read(nameTableBase)
	}
	assert.False(t, cpu.active)
	m.Write(irqEnable, 1)
	assert.True(t, cpu.active)
	m.Write(irqEnable, 0)
	assert.False(t, cpu.active)
	m.Write(irqEnable, 1)
	m.Read(cpu6502.NMIAddress + 1)
	assert.True(t, cpu.active)
	m.(bus.CPUClocker).ClockCPU(1)
	assert.Equal(t, byte(4), m.Read(picc))
	assert.False(t, cpu.active)
}

func TestMapper801RejectsUnsupportedLayout(t *testing.T) {
	b, cart := newMapper801Bus(t)
	cart.NES2.Submapper = 1
	_, err := mapper.New(b)
	assert.Error(t, err)

	cart.NES2.Submapper = 0
	cart.CHR = nil
	_, err = mapper.New(b)
	assert.Error(t, err)
}

// TestPECKDescriptor checks that masked fetches still select the descriptor.
// The emulator samples $0028 one time, after PECK expires.
func TestPECKDescriptor(t *testing.T) {
	for _, test := range []struct {
		name string
		id   uint16
	}{
		{"Former Dawn", 800},
		{"Hover Boots", 801},
	} {
		t.Run(test.name, func(t *testing.T) {
			b, cart := newGraphicsBus(t, test.id)
			m := b.Mapper
			clock := m.(bus.CPUClocker)
			m.Write(regDescriptorMode, extendedModeEnable)
			m.Write(regDescriptorSelect, 0)
			m.Write(regDescriptorBankLow, 5)
			binary.BigEndian.PutUint16(cart.CHR[0x280a:], 0x9632)
			cart.CHR[0x0028] = 0x72 // Ordinary pattern read.
			cart.CHR[0x632028] = 0xe8
			cart.CHR[0x632020] = 0x51
			enableNametableROM(m)
			cart.CHR[5] = 2
			if test.id == 800 {
				m.Write(0x5023, 0) // Map CHR bank zero as on mapper 801.
			}
			assert.Equal(t, byte(0x72), m.Read(0x0028))
			assert.Equal(t, byte(2), b.NameTable.Read(0x2005))
			assert.Equal(t, byte(0xaa), b.NameTable.Read(0x23c0))
			assert.Equal(t, byte(0x51), m.Read(0x0020))
			assert.Equal(t, byte(0xe8), m.Read(0x0028))

			m.Write(peck, 4)
			assert.Equal(t, byte(0), b.NameTable.Read(0x2005))
			assert.Equal(t, byte(0), b.NameTable.Read(0x23c0))
			clock.ClockCPU(4)
			assert.Equal(t, byte(0xe8), m.Read(0x0028))

			// Mask just the attribute and low plane. The next read must
			// use the high plane, then ordinary pattern reads resume.
			assert.Equal(t, byte(2), b.NameTable.Read(0x2005))
			m.Write(peck, 0xff)
			assert.Equal(t, byte(0), b.NameTable.Read(0x23c0))
			assert.Equal(t, byte(0), m.Read(0x0020))
			m.Write(peck, 0)
			assert.Equal(t, byte(0xe8), m.Read(0x0028))
			assert.Equal(t, byte(0x72), m.Read(0x0028))
		})
	}
}

// enableNametableROM shows CHR bank 0 in the first nametable.
func enableNametableROM(m bus.Mapper) {
	m.Write(reg801NametableMode, extendedModeEnable)
	m.Write(reg801NametableSelect, 0)
	m.Write(reg801NametableBankLow, 0)
}

func uploadSwizzleRow(m bus.Mapper, sourceRow, swizzledRow byte) {
	const bytesPerRow = 2
	_ = m.Read(reg801SwizzleMode)
	for range bytesPerRow * int(sourceRow) {
		m.Write(reg801SwizzleData, 0)
	}
	m.Write(reg801SwizzleData, 0) // Keep the nametable selected by the row.
	m.Write(reg801SwizzleData, swizzledRow)
}

func newMapper801Bus(t *testing.T) (*bus.Bus, *cartridge.Cartridge) {
	t.Helper()
	return newGraphicsBus(t, 801)
}

func newGraphicsBus(t *testing.T, id uint16) (*bus.Bus, *cartridge.Cartridge) {
	t.Helper()
	cart := &cartridge.Cartridge{
		Mapper: id,
		PRG:    make([]byte, 4*1024*1024),
		CHR:    make([]byte, 8*1024*1024),
		Mirror: cartridge.Mirror4,
		NES2: &cartridge.NES2Metadata{RAMSizes: cartridge.RAMSizes{
			PRGVolatile: 2 * prgBankSize,
		}},
	}

	b := mappertest.NewBus(cart)
	m, err := mapper.New(b)
	assert.NoError(t, err)
	b.Mapper = m
	return b, cart
}
