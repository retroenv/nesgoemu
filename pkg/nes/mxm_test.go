package nes

import (
	"os"
	"testing"
	"time"

	"github.com/retroenv/nesgoemu/pkg/bus"
	"github.com/retroenv/nesgoemu/pkg/controller"
	"github.com/retroenv/retrogolib/arch/cpu/cpu6502"
	"github.com/retroenv/retrogolib/arch/system/nes/cartridge"
	"github.com/retroenv/retrogolib/arch/system/nes/register"
	"github.com/retroenv/retrogolib/assert"
	"github.com/retroenv/retrogolib/set"
)

const mxmTestMapperID = 800

// Literal MXM register addresses check the decoder independently of its constants.
func TestMXMRegisterTapThroughPPU(t *testing.T) {
	cart := cartridge.New()
	cart.Mapper = mxmTestMapperID
	sys, err := NewSystem(NewOptions(WithCartridge(cart)))
	assert.NoError(t, err)

	// The register tap feeds the mapper's scanline-swizzle index, independently
	// of debugger write observers. A mirrored $200D write must not hit the tap.
	sys.Bus.NameTable.Write(0x2100, 0x42)

	sys.Bus.Mapper.Write(0x50e0, 1)
	_ = sys.Bus.Mapper.Read(0x50e0)

	for range 17 {
		sys.Bus.Mapper.Write(0x50e1, 0)
	}
	sys.Bus.Mapper.Write(0x50e1, 64)

	sys.Bus.PPU.Write(register.PPU_SCROLL, 17)
	sys.Bus.PPU.Write(0x200d, 23)

	assert.Equal(t, byte(0x42), sys.Bus.NameTable.Read(0x2000))
}

func TestMXMSystemBankedNametableInspection(t *testing.T) {
	cart := cartridge.New()
	cart.Mapper = mxmTestMapperID
	sys, err := NewSystem(NewOptions(WithCartridge(cart)))
	assert.NoError(t, err)

	sys.Bus.Mapper.Write(0x5050, 0x80)
	sys.Bus.Mapper.Write(0x5051, 0x80)
	sys.Bus.Mapper.Write(0x5052, 0)
	sys.Bus.Mapper.Write(0x5053, 1)

	// A banked CPU RAM window uploads into the RAM backing the nametable.
	sys.Bus.Mapper.Write(0x5011, 0x80)
	sys.Bus.Mapper.Write(0x5012, 0)
	sys.Bus.Mapper.Write(0x5013, 0)
	sys.Bus.Memory.Write(0x6407, 0x71)

	value, ok := sys.InspectPPU(0x2007)
	assert.True(t, ok)
	assert.Equal(t, byte(0x71), value)
}

func TestMXMSystemBankedCPUInspection(t *testing.T) {
	cart := cartridge.New()
	cart.Mapper = mxmTestMapperID
	cart.NES2 = &cartridge.NES2Metadata{
		RAMSizes: cartridge.RAMSizes{
			PRGVolatile: 0x100000,
		},
	}
	sys, err := NewSystem(NewOptions(WithCartridge(cart)))
	assert.NoError(t, err)

	// Banked RAM can live above $8000, and $6000 need not select RAM bank zero.
	for slot := range byte(2) {
		sys.Bus.Mapper.Write(0x5011, 0x80|slot)
		sys.Bus.Mapper.Write(0x5013, slot+1)

		address := uint16(0x6007) + uint16(slot)*0x2000
		sys.Bus.Memory.Write(address, slot+0x42)

		value, ok := sys.Peek(address)
		assert.True(t, ok)
		assert.Equal(t, slot+0x42, value)
	}
}

// The game is not bundled. Set NESGOEMU_MXM_ROM to run this end-to-end check
// against the separately downloaded Former Dawn v3.2 Mesen demo.
func TestMXMFormerDawnDemo(t *testing.T) {
	path := os.Getenv("NESGOEMU_MXM_ROM")
	if path == "" {
		t.Skip("set NESGOEMU_MXM_ROM to the Former Dawn v3.2 ROM")
	}

	f, err := os.Open(path)
	assert.NoError(t, err)
	defer func() { assert.NoError(t, f.Close()) }()

	cart, err := cartridge.LoadFile(f)
	assert.NoError(t, err)

	sys, err := NewSystem(NewOptions(WithCartridge(cart), WithDisabledAudio()))
	assert.NoError(t, err)
	assert.Equal(t, uint16(mxmTestMapperID), sys.Bus.Mapper.State().ID)

	result := sys.Run(t.Context(), RunOptions{
		Frames:    480,
		MaxCycles: 16_000_000,
		Timeout:   90 * time.Second,

		Inputs: []InputEvent{{
			Frame:   180,
			Buttons: controller.Start,
		}, {
			Frame: 181,
		}},
	})
	assert.Equal(t, ExitSuccess, result.Reason, result.Error)
	assert.Equal(t, uint64(480), result.CompletedFrames)
	stationary := append([]byte(nil), result.Image.Pix...)

	result = sys.Run(t.Context(), RunOptions{
		Frames:    120,
		MaxCycles: 4_000_000,
		Timeout:   30 * time.Second,

		Inputs: []InputEvent{{
			Buttons: controller.Right,
		}},
	})
	assert.Equal(t, ExitSuccess, result.Reason, result.Error)
	assert.NotEqual(t, stationary, result.Image.Pix, "movement must change the rendered game")

	colors := set.New[uint32]()
	for y := range result.Image.Bounds().Dy() {
		for x := range result.Image.Bounds().Dx() {
			c := result.Image.RGBAAt(x, y)
			colors.Add(uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B))
		}
	}

	assert.True(t, colors.Size() > 8, "the game must render more than a blank screen")
}

// TestMXMPICCAfterDMA starts at the first instruction of the IRQ handler.
// The initial PICC phase and RAM flags are inputs, not gameplay observations.
func TestMXMPICCAfterDMA(t *testing.T) {
	for _, game := range []struct {
		name, env               string
		entry, enableDMA, route uint16
		store                   [2]uint16
		second                  [2]byte // PICC after 513-cycle DMA for first reads 0 and 14.
	}{
		{"FormerDawn", "NESGOEMU_MXM_ROM", 0xe0b8, 0x04f8, 0x04e5,
			[2]uint16{0xe39b, 0xe227}, [2]byte{13, 11}},
		{"HoverBoots", "NESGOEMU_MXM_HOVER_ROM", 0xe245, 0x04f4, 0x04e1,
			[2]uint16{0xe543, 0xe3cd}, [2]byte{15, 13}},
	} {
		t.Run(game.name, func(t *testing.T) {
			path := os.Getenv(game.env)
			if path == "" {
				t.Skipf("set %s to the demo ROM", game.env)
			}
			f, err := os.Open(path)
			assert.NoError(t, err)
			defer func() { assert.NoError(t, f.Close()) }()
			cart, err := cartridge.LoadFile(f)
			assert.NoError(t, err)

			for route, store := range game.store {
				for i, phase := range []byte{10, 8} {
					for pad, dma := range []uint64{514, 513} {
						sys, err := NewSystem(NewOptions(WithCartridge(cart), WithDisabledAudio()))
						assert.NoError(t, err)
						sys.Bus.Memory.Write(game.enableDMA, 1)
						sys.Bus.Memory.Write(game.route, byte(route))
						sys.PC = game.entry
						got := replayMXMPICC(t, sys, phase, pad == 1)
						t.Logf("STA $4014 at $%04X, PICC %v, DMA %d, NOP %t, store to store %d",
							got.store, got.reads, got.dma, got.nop, got.total)
						assert.Equal(t, store, got.store)
						assert.Equal(t, dma, got.dma)
						second := (game.second[i] + byte(got.dma-513)) & 15
						assert.Equal(t, []byte{(phase + 6) & 15, second}, got.reads)
						assert.Equal(t, second == 13, got.nop)
						want := got.dma + 22
						if second == 13 {
							want++
						}
						assert.Equal(t, want, got.total)
					}
				}
			}
		})
	}
}

type mxmPICCTrace struct {
	reads      []byte
	store      uint16
	nop        bool
	dma, total uint64
}

func replayMXMPICC(t *testing.T, sys *System, phase byte, pad bool) mxmPICCTrace {
	t.Helper()
	// Change CPU parity with BIT $00. Then align the mapper counter so
	// both runs enter the handler at exactly the same PICC phase.
	if pad {
		entry := sys.PC
		sys.PC = 0
		sys.Bus.Memory.Write(0, 0x24)
		sys.Bus.Memory.Write(1, 0)
		_, err := sys.StepSystem()
		assert.NoError(t, err)
		sys.PC = entry
	}
	m := sys.Bus.Mapper
	m.(bus.CPUClocker).ClockCPU(uint64((phase - m.Read(0x5033)) & 15))

	var trace mxmPICCTrace
	var done bool
	var pc uint16
	defer sys.AddBusCycleObserver(func(c cpu6502.BusCycle) {
		switch {
		case c.Write && c.Address == 0x4014:
			trace.store = pc
		case !c.Write && c.Address == 0x5033:
			trace.reads = append(trace.reads, c.Value)
		case len(trace.reads) == 2 && c.Kind == cpu6502.BusCycleOpcode && c.Value == 0xea:
			trace.nop = true
		case c.Write && c.Address == 0x5082:
			done = true
		}
	})()
	for range 2000 {
		pc = sys.PC
		step, err := sys.StepSystem()
		assert.NoError(t, err)
		if trace.store != 0 {
			trace.total += step.CPUCycles
			if pc == trace.store+3 {
				// The first read after STA stalls for DMA before the three-cycle JMP.
				trace.dma = step.CPUCycles - 3
			}
		}
		if done {
			return trace
		}
	}
	t.Fatal("did not reach PECK")
	return trace
}
