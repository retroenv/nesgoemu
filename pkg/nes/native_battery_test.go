package nes

import (
	"bytes"
	"testing"

	"github.com/retroenv/retrogolib/arch/system/nes/cartridge"
	"github.com/retroenv/retrogolib/assert"
)

// TestNativeNROMBatteryRAMSurvivesPowerCycle maps the nonvolatile PRG-RAM of
// an NROM board at $6000-$7FFF and carries it to a new board.
func TestNativeNROMBatteryRAMSurvivesPowerCycle(t *testing.T) {
	options := NativeOptions{
		Mapper:  0,
		Mirror:  cartridge.MirrorHorizontal,
		CHR:     make([]byte, 0x2000),
		Battery: 1,
		NES2:    &cartridge.NES2Metadata{RAMSizes: cartridge.RAMSizes{PRGNonvolatile: 0x2000}},
	}
	first, err := NewNative(options)
	assert.NoError(t, err)
	first.Write(0x6000, 0x41)
	first.Write(0x7fff, 0x5a)
	assert.Equal(t, byte(0x41), first.Read(0x6000))
	assert.Equal(t, byte(0x5a), first.Read(0x7fff))

	var saved bytes.Buffer
	assert.NoError(t, first.SaveBattery(&saved))
	assert.Equal(t, 0x2000, saved.Len())

	second, err := NewNative(options)
	assert.NoError(t, err)
	assert.Equal(t, byte(0), second.Read(0x6000))
	assert.NoError(t, second.LoadBattery(bytes.NewReader(saved.Bytes())))
	assert.Equal(t, byte(0x41), second.Read(0x6000))
	assert.Equal(t, byte(0x5a), second.Read(0x7fff))
}

// TestNativeBoardWithoutBatterySavesNothing keeps a board without
// nonvolatile PRG-RAM out of the battery path.
func TestNativeBoardWithoutBatterySavesNothing(t *testing.T) {
	device, err := NewNative(NativeOptions{
		CHR:    make([]byte, 0x2000),
		Mirror: cartridge.MirrorHorizontal,
		NES2:   &cartridge.NES2Metadata{},
	})
	assert.NoError(t, err)
	var saved bytes.Buffer
	assert.NoError(t, device.SaveBattery(&saved))
	assert.Equal(t, 0, saved.Len())
	assert.NoError(t, device.LoadBattery(bytes.NewReader([]byte{1})))
}
