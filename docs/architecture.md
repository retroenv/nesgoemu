# Architecture

`cmd/nesgoemu/main.go` loads the ROM, configures options, and starts `pkg/nes`.

```text
ROM file -> cartridge loader -> NES system -> bus -> CPU/PPU/APU/controllers -> GUI or console output
```

The bus connects the hardware components. Mappers translate cartridge reads and
writes into PRG, CHR, and nametable accesses.

## Packages

| Package | Responsibility |
| --- | --- |
| `pkg/apu` | APU registers, sound channels, frame counter, mixing, and audio output |
| `pkg/bus` | Connections between hardware components |
| `pkg/controller` | Controller state and button mapping |
| `pkg/display` | GUI display filters: NTSC signal decoding, scanlines, and mask |
| `pkg/mapper` | Mapper construction |
| `pkg/mapper/mapperbase` | Shared banking, hooks, and nametable support |
| `pkg/mapper/mapperdb` | Mapper catalog and hardware-family implementations |
| `pkg/memory` | CPU memory access |
| `pkg/nes` | Startup, input, tracing, and GUI or console output |
| `pkg/nes/debugger` | HTTP access to CPU, mapper, palette, and nametable state |
| `pkg/ppu` | PPU registers, memory, palettes, nametables, sprites, tiles, and rendering |
| `internal/testroms` | Test ROMs and expected traces |

## Shared Library and ROM Loading

[retrogolib](https://github.com/retroenv/retrogolib) provides the CPU core
(`arch/cpu/cpu6502`), ROM loading and saving, system constants, application
lifecycle, input types, and SDL support.

`cartridge.LoadFile` reads iNES and NES 2.0 files. Pass the returned cartridge to
`nes.WithCartridge`. The system bus retains that cartridge, so ROM metadata has
one owner. Retrogolib tests the file format; `pkg/nes` tests emulator integration.

`Cartridge.NES2.RAMSizes` gives volatile and nonvolatile PRG and CHR RAM sizes
in bytes. Zero means no memory. For legacy iNES, `Cartridge.NES2` is nil and
`Cartridge.RAM` holds the PRG RAM bank count. This keeps unspecified legacy sizes
distinct from explicit zero sizes. See the [NES 2.0 specification](https://www.nesdev.org/wiki/NES_2.0).

## Mapper Support

See the [supported mapper tables](../README.md#supported-mappers) for mapper IDs
and hardware documentation.

`pkg/mapper` creates the shared mapper base and delegates mapper selection to
the catalog in `pkg/mapper/mapperdb`. Each hardware family has its own package
under the catalog. Mapper implementation files use a four-digit mapper number,
such as `mapper0001_mmc1.go`.

### Optional Mapper Capabilities

All mappers implement `bus.Mapper`. A mapper can also implement one or more
small interfaces from `pkg/bus/mapper_capabilities.go` and `pkg/bus/graphics.go`:

| Interface | Behavior |
| --- | --- |
| `BatteryMapper` | Loads and saves persistent cartridge data while emulation is stopped. |
| `CPUClocker` | Receives each elapsed CPU cycle before the system advances the PPU. |
| `MapperGraphicsObserver` | Reports mapper graphics events: effective CHR mappings, graphics memory uploads, and nametable page fetches. |
| `MapperResetter` | Resets mapper registers and bank state before the PPU and CPU reset. |
| `PCMReader` | Supplies the value for a CPU read from `$4011` instead of the APU. |
| `PPUTicker` | Receives the current cycle, scanline, and rendering state after each PPU clock advances. |
| `SpriteExtFetcher` | Receives the OAM index and sprite height before each sprite pattern read. An index of `-1` identifies an empty sprite slot. The PPU clears the active entry with `(-1, 0)` after the read. |
| `TimingEnabler` | Enables detailed bus timing once when the PPU connects to the mapper. |

Components detect these interfaces at run time. A mapper that does not implement
an optional interface keeps the standard emulator behavior.

Graphics events run on the emulation goroutine without a mapper lock held.
The shared mapper base reports effective CHR mapping changes. Events do not
declare game frame boundaries.

### Pictures Without a Running System

`ppu.Picture` holds the registers and the memory that make one picture. Its
`Render` method draws the picture with the PPU and needs no CPU or mapper. A tool
can use it to show PPU state that it reads from a console or a cartridge. It
cannot show changes in the middle of a frame.

## Hardware Topics

| Topic | Page |
| --- | --- |
| Display palette and the CRT and NTSC display filters | [display.md](display.md) |
| APU emulation and audio output | [audio.md](audio.md) |
| Open bus of the CPU, PPU, and video memory buses | [open-bus.md](open-bus.md) |