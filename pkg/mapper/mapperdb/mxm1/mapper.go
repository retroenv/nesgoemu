// Package mxm1 implements mapper 800 for Former Dawn Demo v3.2, mapper 801
// for Former Dawn Hover Boots Demo, and mapper 128 for Bad Apple Ultimate NES
// Demake. All three use submapper 0. Mapper 128 reads graphics and PCM data
// from a file that the ROM selects.
// The package does not implement expansion audio or CRT display effects.
//
// The Mini Mapper board (220, submapper 1, the House of Truth demo) uses
// a different register protocol and graphics packing. Its flashcart FPGA
// configurations are evidence for that board. They are not a specification for
// this mapper.
//
// On mappers 800 and 801, the CPU banks PRG ROM and WorkRam. It uploads
// graphics descriptors and predecoded tiles into WorkRam. The mapper detects
// the PPU sequence of name, attribute, and pattern fetches. It replaces the
// bytes of these fetches with bytes from the tables. The PPU uses those bytes
// to render the graphics.
//
// The two mappers have different references. For mapper 800, it is the emulator
// in the demo package. For mapper 801, it is the FPGA configuration in the Hover
// Boots release. That configuration does not have all functions of the emulator.
// This implementation updates the vertical counter when the CPU writes to it.
package mxm1

import (
	"fmt"

	"github.com/retroenv/nesgoemu/pkg/bus"
	"github.com/retroenv/nesgoemu/pkg/feature"
	"github.com/retroenv/nesgoemu/pkg/mapper/mapperbase"
	"github.com/retroenv/nesgoemu/pkg/ppu/renderstate"
	"github.com/retroenv/retrogolib/arch/cpu/cpu6502"
	"github.com/retroenv/retrogolib/arch/system/nes"
	"github.com/retroenv/retrogolib/arch/system/nes/cartridge"
	"github.com/retroenv/retrogolib/arch/system/nes/register"
)

// settings holds the values that are different on mappers 800 and 801. The code
// uses isMapper801 only where the behavior is different.
type settings struct {
	isMapper801 bool

	features       []feature.ID
	identification string
	piccLoad       byte // PICC value on the first CPU clock that sees a new pending IRQ.
	snapshotFormat string
	validateLayout func(*cartridge.Cartridge) error

	// These masks select the register bits that the mapper uses.
	chrSelectMask    byte
	manualScrollMask byte
	patternRAMMask   byte // Pattern source in the descriptor selector. Zero on mapper 801.
	prgBankMask      uint16
	swizzlePageMask  byte
}

// window caches an effective mapping. It is separate from the register
// readback. A write to a source selector can change the register state before
// a write to a bank byte rebuilds the mapping. Do not mix the two.
type window struct {
	data     []byte
	offset   int
	prg      bool
	writable bool
}

type registers struct {
	prgBanks  [cpuWindowCount]uint16
	prgFlags  [cpuWindowCount]byte
	prgMode   byte
	prgSelect byte

	altBank    uint16
	altEnabled bool
	altRAM     bool

	chrBanks  [chrWindowCount]uint16
	chrMode   byte
	chrRAM    [chrWindowCount]bool
	chrSelect byte

	irqEnabled      bool
	irqData         byte
	irqPending      bool
	picc            byte
	irqTarget       byte
	previousPending bool
	scanline        byte

	attributeMode byte
	descriptor    graphicsBanks
	descriptorRAM [ntWindowCount]bool
	patternRAM    [ntWindowCount]bool

	nametable graphicsBanks
	ntMode    byte
	ntRAM     [ntWindowCount]bool

	secondSet       bool
	spriteMode      bool
	spriteSecondSet bool
	wideBanks       bool

	peckCycles byte
	readLatch  byte
	writeBank  uint16

	copyDestination byte
	copyFrom        uint16
	copySource      byte
	copyTo          uint16

	metatileEnabled bool
	metatileFrame   byte
	metatileStride  byte
	metatileTables  [ntWindowCount]byte

	swizzleCursor  uint16
	swizzleEnabled bool
	swizzlePage    byte
	swizzleTable   [swizzleTableSize]byte

	swizzleNTFlip801   bool
	swizzleOffset801   byte
	swizzlePosition801 byte

	stateCursor byte

	manualScroll     byte
	ppuRegisters     [ppuRegisterCount]byte
	scrollDirty      bool
	verticalPosition byte
}

// fetchState tracks PPU fetch sequences and the data latched for each tile.
type fetchState struct {
	dummyAttribute    bool
	frameStart        bool
	inFrame           bool
	lastAddress       uint16
	nameReads         uint32
	previousNameReads byte
	repeatCount       byte

	metatileFetchesLeft byte
	metatileHigh        byte
	metatileLow         byte
	metatilePalette     byte

	descriptorFetchesLeft byte
	tileFineY             byte
	tileOffset            uint16
	tileTable             byte
}

// Mapper supplies the CPU windows, PPU fetch substitutions, and scanline IRQ
// of MXM-1.
type Mapper struct {
	*mapperbase.Base
	settings
	registers

	fetch fetchState
	lines lineTimer

	chrROM []byte
	prgROM []byte
	ram    []byte

	cpuWindows [cpuWindowCount]window
	ntWindows  [ntWindowCount]window
	ppuWindows [chrWindowCount]window
}

// Reset restores the mapper registers. It does not erase cartridge RAM.
func (m *Mapper) Reset() {
	m.fetch = fetchState{}
	m.lines = lineTimer{}
	m.registers = registers{
		prgBanks:        [cpuWindowCount]uint16{0, 0, 1, 2, lastPRGBank},
		metatileStride:  metatileDefaultStride,
		copySource:      copySourcePRG,
		copyDestination: copySourceRAM,
	}

	if !m.isMapper801 && len(m.ram) > ntBankSize {
		m.prgFlags[0] = bankSourceRAM
	}

	for slot, bank := range m.prgBanks {
		m.mapCPU(slot, bank, m.prgFlags[slot])
	}

	for slot := range m.ppuWindows {
		m.ppuWindows[slot] = window{data: m.chrROM}
		if !m.isMapper801 {
			m.ppuWindows[slot].offset = (initialCHRBank + slot) * chrBankSize
		}
	}

	if !m.isMapper801 {
		m.ppuWindows[initialCHRExceptionSlot].offset = initialCHRExceptionBank * chrBankSize
	}

	m.ntWindows = [ntWindowCount]window{}
	m.SetMapperIRQ(false)
}

// TickPPU marks the second dummy fetch in each sprite slot (dots 259, 267, ...,
// 315). The demo counts 42 tile-name reads for each scanline. nesgoemu makes a
// dummy nametable read at these dots, as the hardware does. The mapper treats
// it as an attribute read, so the phase gate keeps the timing that the demo
// expects. This applies only to this mapper.
func (m *Mapper) TickPPU(cycle, scanLine int, rendering bool) {
	m.lines.tick()
	m.fetch.dummyAttribute = rendering && renderstate.IsRenderLine(scanLine) &&
		cycle >= firstDummyAttribute && cycle <= lastDummyAttribute && (cycle-firstDummyAttribute)%spriteFetchSlotDots == 0
}

// Read handles CPU memory and pattern-table reads. Nametable reads use the
// nametable hook, so they are not confused with the CPU register space at
// $2000.
func (m *Mapper) Read(address uint16) byte {
	if address < nes.PatternTableEndExclusive {
		return m.readVRAM(address)
	}

	if address == cpu6502.NMIAddress {
		// Reading the low byte of the NMI vector starts a new frame for the
		// scanline detector. Debugger peeks must not cause this side effect.
		m.fetch.inFrame = false
		m.fetch.lastAddress = 0
		m.fetch.repeatCount = 0
		m.scanline = 0
		m.lines.startVerticalBlank()
		m.irqPending = false
		m.SetMapperIRQ(false)
	}

	if address < cpuWindowBase {
		return m.readRegister(address)
	}

	slot := int(address-cpuWindowBase) / prgBankSize
	w := m.cpuReadWindow(slot)
	value := readWrapped(w.data, w.offset+int(address&prgOffsetMask), m.OpenBus())
	if m.prgFlags[slot]&prgGraphicsLatch != 0 {
		// The graphics aperture hides the data of the original CPU read.
		// Software gets the byte with a later read of $50B0.
		m.MarkFeature(feature.GraphicsReadLatch)
		m.readLatch = value
		return 0
	}

	return value
}

// Write handles mapper registers, mapped cartridge RAM, and pattern writes.
func (m *Mapper) Write(address uint16, value byte) {
	if address < nes.PatternTableEndExclusive {
		m.writeVRAM(address, value)
		return
	}

	if address < cpuWindowBase {
		m.writeRegister(address, value)
		return
	}

	w := m.cpuWindows[int(address-cpuWindowBase)/prgBankSize]
	if w.writable {
		m.MarkFeature(feature.PRGRAM)
		writeWrapped(w.data, w.offset+int(address&prgOffsetMask), value)
	}
}

// ObservePPURegisterWrite records writes to $2000-$2006. It ignores writes to
// $2007 and to the register mirrors at $2008-$3FFF.
func (m *Mapper) ObservePPURegisterWrite(address uint16, value byte) {
	if address >= register.PPU_CTRL && address <= register.PPU_ADDR {
		m.ppuRegisters[address&ppuRegisterMask] = value
		if address == register.PPU_SCROLL {
			m.scrollDirty = true
		}
	}
}

// ClockCPU advances PICC and the PECK countdown.
// PICC reloads when the IRQ becomes pending and keeps counting after acknowledgement.
func (m *Mapper) ClockCPU(cycles uint64) {
	for range cycles {
		m.picc = (m.picc + 1) & piccMask
		if m.irqPending && !m.previousPending {
			m.picc = m.piccLoad
		}

		m.previousPending = m.irqPending

		if m.peckCycles != 0 {
			m.peckCycles--
		}
	}
}

// State reports the offsets of the effective ROM and RAM windows. It has no
// bus effects.
func (m *Mapper) State() bus.MapperState {
	state := bus.MapperState{
		ID:         m.Cartridge().Mapper,
		Name:       name,
		PrgWindows: make([]int, prgWindowCount),
		ChrWindows: make([]int, chrWindowCount),
	}

	for i := range state.PrgWindows {
		w := m.cpuReadWindow(i + 1)
		if len(w.data) != 0 {
			state.PrgWindows[i] = w.offset % len(w.data) / prgBankSize
		}
	}

	for i, w := range m.ppuWindows {
		state.ChrWindows[i] = w.offset / chrBankSize
	}

	return state
}

func (m *Mapper) readNameTable(address uint16) (byte, bool) {
	return m.readVRAM(address), true
}

func (m *Mapper) writeNameTable(address uint16, value byte) bool {
	if !m.nametable.enabled {
		// The default write handles four-screen and mirroring data.
		return false
	}

	m.writeVRAM(address, value)
	return true
}

func newMapper(base *mapperbase.Base, s settings) (bus.Mapper, error) {
	cart := base.Cartridge()
	if err := mapperbase.ValidateRAMSizes(cart); err != nil {
		return nil, fmt.Errorf("checking RAM sizes: %w", err)
	}
	if cart.NES2 != nil && cart.NES2.Submapper != 0 {
		return nil, fmt.Errorf("MXM-1 submapper %d is not supported", cart.NES2.Submapper)
	}
	if err := s.validateLayout(cart); err != nil {
		return nil, err
	}

	ramSize := mapperbase.PrgRAMSize(cart)
	chrSize := defaultCHRRAM
	if cart.NES2 != nil {
		chrSize = mapperbase.ChrRAMTotal(cart.NES2.RAMSizes)
	}

	m := &Mapper{
		Base:     base,
		settings: s,
		prgROM:   cart.PRG,
		chrROM:   cart.CHR,
		// MXM-1 adds one nametable page to the PRG RAM of the header.
		ram: make([]byte, ramSize+ntBankSize),
	}

	m.SetName(name)
	m.SetPrgRAM(m.ram)
	m.SetChrRAM(make([]byte, chrSize)) // No register maps this memory.
	m.SetPrgWindowSize(prgBankSize)
	m.SetChrWindowSize(chrBankSize)
	if err := m.Base.Initialize(); err != nil {
		return nil, fmt.Errorf("initializing mapper: %w", err)
	}

	for _, id := range m.features {
		m.DeclareFeature(id)
	}

	m.NameTableMemory().SetReadHook(m.readNameTable)
	m.NameTableMemory().SetWriteHook(m.writeNameTable)
	m.Reset()

	return m, nil
}

func readWrapped(data []byte, offset int, fallback byte) byte {
	if len(data) == 0 {
		return fallback
	}

	return data[offset%len(data)]
}

func writeWrapped(data []byte, offset int, value byte) {
	if len(data) > 0 {
		data[offset%len(data)] = value
	}
}
