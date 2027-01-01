package nes

import (
	"bytes"
	"io"
	"testing"

	"github.com/retroenv/nesgoemu/pkg/mapper/mapperbase"
	"github.com/retroenv/retrogolib/arch/system/nes"
	"github.com/retroenv/retrogolib/arch/system/nes/cartridge"
	"github.com/retroenv/retrogolib/arch/system/nes/codedatalog"
	"github.com/retroenv/retrogolib/arch/system/nes/register"
	"github.com/retroenv/retrogolib/assert"
)

const mmc3RAMProtectionRegister = 0xa001

func TestPeekReadsRAM(t *testing.T) {
	sys, err := NewSystem(NewOptions(WithCartridge(cartridge.New())))
	assert.NoError(t, err)
	sys.Bus.Memory.Write(0x0010, 0x2a)

	value, ok := sys.Peek(0x0010)

	assert.True(t, ok)
	assert.Equal(t, byte(0x2a), value)

	sys.Bus.Memory.Write(0x07ff, 0x43)
	value, ok = sys.Peek(0x1fff)
	assert.True(t, ok)
	assert.Equal(t, byte(0x43), value)
}

func TestPeekReadsPRGRAMBoundaries(t *testing.T) {
	cart := cartridge.New()
	cart.Mapper = rainbowMapperID
	cart.PRG[0] = 0xab
	cart.NES2 = &cartridge.NES2Metadata{
		RAMSizes: cartridge.RAMSizes{
			PRGVolatile: mapperbase.PRGRAMEnd - mapperbase.PRGRAMStart + 1,
		},
	}
	sys, err := NewSystem(NewOptions(WithCartridge(cart)))
	assert.NoError(t, err)

	for _, address := range []uint16{0x6000, 0x7fff} {
		value, ok := sys.Peek(address)
		assert.True(t, ok)
		assert.Equal(t, cart.PRG[int(address)-mapperbase.PRGRAMStart], value)
	}

	_, ok := sys.Peek(0x5fff)
	assert.False(t, ok)
	value, ok := sys.Peek(nes.CodeBaseAddress)
	assert.True(t, ok)
	assert.Equal(t, cart.PRG[0], value)
}

func TestPeekRefusesRegister(t *testing.T) {
	sys, err := NewSystem(NewOptions(WithCartridge(cartridge.New())))
	assert.NoError(t, err)

	_, ok := sys.Peek(register.PPU_STATUS)

	assert.False(t, ok)
}

func TestPeekReadsPRGROM(t *testing.T) {
	cart := cartridge.New()
	cart.PRG[0] = 0xab
	sys, err := NewSystem(NewOptions(WithCartridge(cart)))
	assert.NoError(t, err)

	value, ok := sys.Peek(nes.CodeBaseAddress)

	assert.True(t, ok)
	assert.Equal(t, byte(0xab), value)
}

func TestPeekRangeStopsAtUnreadable(t *testing.T) {
	sys, err := NewSystem(NewOptions(WithCartridge(cartridge.New())))
	assert.NoError(t, err)
	sys.Bus.Memory.Write(0x10, 0x01)
	sys.Bus.Memory.Write(0x11, 0x02)

	data := sys.PeekRange(0x10, 2)
	assert.Equal(t, []byte{0x01, 0x02}, data)

	// The range crosses into the register area at $2000.
	truncated := sys.PeekRange(0x1ffe, 4)
	assert.Len(t, truncated, 2)
}

func TestPRGLocation(t *testing.T) {
	sys, err := NewSystem(NewOptions(WithCartridge(cartridge.New())))
	assert.NoError(t, err)

	_, offset, ok := sys.PRGLocation(nes.CodeBaseAddress)

	assert.True(t, ok)
	assert.Equal(t, 0, offset)
}

func TestPokeRAMRespectsMapperWriteProtection(t *testing.T) {
	const (
		ramEnabled    = 0x80
		ramProtected  = 0xc0
		ramValue      = 0x42
		rejectedValue = 0xff
	)

	cart := cartridge.New()
	cart.Mapper = 4
	sys, err := NewSystem(NewOptions(WithCartridge(cart)))
	assert.NoError(t, err)

	sys.Bus.Mapper.Write(mmc3RAMProtectionRegister, ramEnabled)
	assert.True(t, sys.CanPokeRAM(mapperbase.PRGRAMStart))
	assert.True(t, sys.PokeRAM(mapperbase.PRGRAMStart, ramValue))
	value := sys.Bus.Mapper.Read(mapperbase.PRGRAMStart)
	assert.Equal(t, byte(ramValue), value)

	sys.Bus.Mapper.Write(mmc3RAMProtectionRegister, ramProtected)
	assert.False(t, sys.CanPokeRAM(mapperbase.PRGRAMStart))
	assert.False(t, sys.PokeRAM(mapperbase.PRGRAMStart, rejectedValue))
	value = sys.Bus.Mapper.Read(mapperbase.PRGRAMStart)
	assert.Equal(t, byte(ramValue), value)
}

func TestMapper128LowPRGLocation(t *testing.T) {
	const address, offset = 0x6000, 0x42000
	cart := &cartridge.Cartridge{
		Mapper: 128,
		PRG:    make([]byte, 0x200000),
		CHR:    make([]byte, 0x40000),
		Mirror: cartridge.Mirror4,
		NES2:   &cartridge.NES2Metadata{},
	}
	// LDA $6000 from the first bank at $8000.
	copy(cart.PRG, []byte{0xad, 0x00, 0x60})
	cart.PRG[offset] = 0x7a
	sys, err := NewSystem(NewOptions(WithCartridge(cart), WithCartridgeMediaOpener(func(string) (io.ReaderAt, error) {
		return bytes.NewReader(nil), nil
	})))
	assert.NoError(t, err)
	sys.Bus.Memory.Write(0x5011, 0)
	sys.Bus.Memory.Write(0x5013, 0x21)

	got, ok := sys.Peek(address)
	assert.True(t, ok)
	assert.Equal(t, byte(0x7a), got)
	bank, gotOffset, ok := sys.PRGLocation(address)
	assert.True(t, ok)
	assert.Equal(t, offset, gotOffset)
	assert.Equal(t, 0x21, bank)

	recorder := sys.NewCDLRecorder()
	recorder.Start()
	defer recorder.Stop()
	sys.PC = 0x8000
	_, err = sys.StepSystem()
	assert.NoError(t, err)
	flags, err := recorder.PRGRange(offset, 1)
	assert.NoError(t, err)
	assert.Equal(t, []codedatalog.PrgFlag{codedatalog.Data.WithMapping(address)}, flags)
}
