package mxm1

import (
	"bytes"
	"testing"

	"github.com/retroenv/nesgoemu/internal/stateio"
	"github.com/retroenv/nesgoemu/pkg/mapper/internal/mappertest"
	"github.com/retroenv/nesgoemu/pkg/mapper/mapperbase"
	"github.com/retroenv/retrogolib/arch/system/nes/cartridge"
	"github.com/retroenv/retrogolib/assert"
)

func TestStateKeepsEffectiveWindowsAndRegisterLatches(t *testing.T) {
	const (
		readLatchValue = 0x55
		ramValue       = 0xaa
	)
	m, _ := newTestMapper(t)
	m.prgSelect = 2
	m.prgBanks[2] = 7
	m.readLatch = readLatchValue
	m.swizzleNTFlip801 = true
	m.swizzleOffset801 = 7
	m.swizzlePosition801 = 9
	m.fetch.metatileFetchesLeft = 2
	m.fetch.metatileLow = 3
	m.ram[0] = ramValue
	m.cpuWindows[2] = window{
		data:     m.ram,
		offset:   0,
		writable: true,
	}
	m.ppuWindows[0] = window{
		data:     m.ram,
		offset:   0,
		writable: true,
	}
	m.ntWindows[1] = window{
		data:   m.chrROM,
		offset: 0,
	}
	var state bytes.Buffer
	assert.NoError(t, m.TransferState(stateio.NewWriter(&state)))
	next, _ := newTestMapper(t)
	assert.NoError(t, next.TransferState(stateio.NewReader(bytes.NewReader(state.Bytes()))))
	assert.Equal(t, byte(2), next.prgSelect)
	assert.Equal(t, uint16(7), next.prgBanks[2])
	assert.Equal(t, byte(readLatchValue), next.readLatch)
	assert.True(t, next.swizzleNTFlip801)
	assert.Equal(t, byte(7), next.swizzleOffset801)
	assert.Equal(t, byte(9), next.swizzlePosition801)
	assert.Equal(t, byte(2), next.fetch.metatileFetchesLeft)
	assert.Equal(t, byte(3), next.fetch.metatileLow)
	assert.True(t, &next.cpuWindows[2].data[0] == &next.ram[0])
	assert.True(t, &next.ppuWindows[0].data[0] == &next.ram[0])
	assert.Equal(t, byte(ramValue), next.cpuWindows[2].data[0])
	var after bytes.Buffer
	assert.NoError(t, next.TransferState(stateio.NewWriter(&after)))
	assert.Equal(t, state.Bytes(), after.Bytes())
}

// TestState801KeepsWorkRAMWindow checks a CPU window that maps the PRG RAM of
// mapper 801. The window excludes the nametable page at the end of the memory.
func TestState801KeepsWorkRAMWindow(t *testing.T) {
	const (
		address    = 0x8000
		savedValue = 0x5a
		nextValue  = 0xa5
		slot       = 1
	)
	m := newTestMapper801(t)
	m.mapCPU(slot, 1, bankSourceRAM)
	m.Write(address, savedValue)

	var state bytes.Buffer
	assert.NoError(t, m.TransferState(stateio.NewWriter(&state)))

	next := newTestMapper801(t)
	assert.NoError(t, next.TransferState(stateio.NewReader(bytes.NewReader(state.Bytes()))))
	assert.Equal(t, byte(savedValue), next.Read(address))
	assert.Len(t, next.cpuWindows[slot].data, len(next.ram)-ntBankSize)

	next.Write(address, nextValue)
	assert.Equal(t, byte(nextValue), next.ram[prgBankSize])
}

func newTestMapper801(t *testing.T) *Mapper {
	t.Helper()

	b := mappertest.NewBus(&cartridge.Cartridge{
		Mapper: 801,
		PRG:    make([]byte, prgWindowCount*prgBankSize),
		CHR:    make([]byte, chrBankSize),
		Mirror: cartridge.Mirror4,
		NES2: &cartridge.NES2Metadata{RAMSizes: cartridge.RAMSizes{
			PRGVolatile: 2 * prgBankSize,
		}},
	})
	m, err := New801(mapperbase.New(b))
	assert.NoError(t, err)

	return m.(*Mapper)
}

// TestStateRejectsInvalidSelectors covers values that are indexes of fixed
// tables.
func TestStateRejectsInvalidSelectors(t *testing.T) {
	tests := []struct {
		name string

		set func(*Mapper)
	}{
		{
			name: "PRG select",
			set:  func(m *Mapper) { m.prgSelect = prgSelectMask + 1 },
		},
		{
			name: "CHR select",
			set:  func(m *Mapper) { m.chrSelect = chrSelectMask + 1 },
		},
		{
			name: "descriptor",
			set:  func(m *Mapper) { m.descriptor.selected = ntSelectMask + 1 },
		},
		{
			name: "nametable",
			set:  func(m *Mapper) { m.nametable.selected = ntSelectMask + 1 },
		},
		{
			name: "swizzle page",
			set:  func(m *Mapper) { m.swizzlePage = swizzlePageMask + 1 },
		},
		{
			name: "tile table",
			set:  func(m *Mapper) { m.fetch.tileTable = ntSelectMask + 1 },
		},
		{
			name: "metatile fetches",
			set:  func(m *Mapper) { m.fetch.metatileFetchesLeft = postNameFetchCount + 1 },
		},
		{
			name: "window offset",
			set:  func(m *Mapper) { m.cpuWindows[1].offset = maxWindowOffset + 1 },
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			m, _ := newTestMapper(t)
			test.set(m)
			mappertest.RejectsState(t, m)
		})
	}
}

// TestState801SelectorLimits checks the registers with a different width on
// mapper 801. It has more CHR selector values and fewer swizzle pages.
func TestState801SelectorLimits(t *testing.T) {
	m := newTestMapper801(t)
	m.chrSelect = chrSelectMask801
	m.swizzlePage = swizzlePageMask801
	var state bytes.Buffer
	assert.NoError(t, m.TransferState(stateio.NewWriter(&state)))
	assert.NoError(t, m.TransferState(stateio.NewReader(&state)))

	m.swizzlePage = swizzlePageMask801 + 1
	mappertest.RejectsState(t, m)
}
