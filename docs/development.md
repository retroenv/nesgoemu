# Development

How to build, test, and change nesgoemu.

| Page | Content |
| --- | --- |
| [debugging.md](debugging.md) | CPU trace, web debugger, automated runs |
| [debug-printing.md](debug-printing.md) | Print text and values from a ROM |
| [mcp.md](mcp.md) | Control the emulator from an AI agent |
| [architecture.md](architecture.md) | Packages and data flow, with links to the [display](display.md), [audio](audio.md), and [open bus](open-bus.md) pages |

## Setup

You need Go 1.25 or later and Make. SDL is necessary only to run the GUI.

```bash
git clone https://github.com/retroenv/nesgoemu.git
cd nesgoemu
make install-linters
make build-all
make test
```

## Commands

| Command | Action |
| --- | --- |
| `make build-all` | Build all packages. |
| `make test` | Install the emulator and run all tests with the race detector. |
| `make lint` | Run `golangci-lint` and `retrogolint`. |
| `make test-coverage` | Run the tests and write a coverage profile. |
| `make test-coverage-web` | Show the coverage in a browser. |
| `make install-linters` | Install the configured linter versions. |
| `make release-snapshot` | Build release binaries from the current state with GoReleaser. |
| `make release` | Build and publish release binaries for the current tag. |

Before you send a change, run `go fmt ./...`, `make test`, and `make lint`.
Put one feature or fix in each pull request, and add tests for new behavior.

## Code Layout

See [architecture.md](architecture.md) for the packages and the data flow.

### Add a Mapper

1. Add the implementation and its tests to the hardware-family package under
   `pkg/mapper/mapperdb`. Name the file `mapperNNNN_name.go`, with a four-digit
   mapper number.
2. Add the constructor to `pkg/mapper/mapperdb/catalog.go`.
3. Add the mapper to the [supported mapper tables](../README.md#supported-mappers).

## Test ROMs

The test ROMs and their expected results are in `internal/testroms`. `make test`
runs them. The tests do not download data.

| Fixture | Command | Check |
| --- | --- | --- |
| nestest | `go test ./internal/testroms/nestest` | CPU execution against a reference trace |
| APU | `go test -race -timeout 5m ./internal/testroms/apu` | Channel status, frame timing, IRQ timing, and reset |
| openbus | `go test ./internal/testroms/openbus` | PPU open bus (blargg) |

`nestest_no_ppu.log` is the official nestest log without the PPU column. The
`= XX` fields show the value that a read of the operand returns. For I/O
registers, this value includes the open bus value. The trace read is a real bus
access and changes the open bus state.

Compare a nestest trace of the binary with the reference:

```bash
go run ./cmd/nesgoemu -c -t -e 0xc000 -s 0x0001 internal/testroms/nestest/nestest.nes > trace.log
diff -u internal/testroms/nestest/nestest_no_ppu.log trace.log
```

The openbus ROM writes its result to PRG RAM at `$6000`. Zero means passed. See
the [APU fixture guide](../internal/testroms/apu/README.md) for the result
protocols of the APU ROMs.

## Profiling

nesgoemu has no profiling flags. Profile the nestest workload with Go test:

```bash
go test -run TestNestest -cpuprofile cpu.prof ./internal/testroms/nestest
go tool pprof cpu.prof
```

## Resources

- [NESdev Wiki](https://www.nesdev.org/wiki/Nesdev_Wiki): NES hardware reference.
- [retrogolib](https://github.com/retroenv/retrogolib): CPU core, ROM loading, and SDL support.
