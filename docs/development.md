# Development

Development workflow, project structure, testing, and contribution notes for nesgoemu.

## Common Commands

```bash
make build-all
make lint
make test
make test-coverage
make test-coverage-web
make install-linters
```

`make build-all` builds all packages. `make lint` runs `golangci-lint` and
`retrogolint`. `make test` installs the emulator and runs the full test suite
with the race detector.

## Prerequisites

- Go 1.25 or later
- Make
- `golangci-lint` and `retrogolint` for `make lint`
- SDL3 or SDL2 runtime libraries only when running GUI mode

Install the configured linter versions with:

```bash
make install-linters
```

## Local Workflow

```bash
git clone https://github.com/retroenv/nesgoemu.git
cd nesgoemu
make build-all
make test
make lint
```

Recommended development cycle:

1. Make a focused change.
2. Run `go fmt ./...` if Go files changed.
3. Run `make test`.
4. Run `make lint` before sending changes.
5. Validate emulator behavior with a relevant ROM or test fixture.

## Architecture

Core NES hardware components:

- **CPU** (`pkg/bus/cpu.go`): 6502 processor integration through retrogolib.
- **PPU** (`pkg/ppu/`): Picture Processing Unit registers, memory, and rendering.
- **APU** (`pkg/apu/`): Audio Processing Unit registers, sound channels, frame counter, and audio output.
- **Display** (`pkg/display/`): GUI display filters.
- **Bus** (`pkg/bus/`): System interconnect for CPU, PPU, controllers, mapper, and cartridge state.
- **Mappers** (`pkg/mapper/`): Mapper construction, catalog selection, cartridge banking, and nametable mirroring.
- **System** (`pkg/nes/`): Emulator startup, options, tracing, GUI toggle, and debugger setup.

See [architecture.md](architecture.md) for the package map and the
[README](../README.md#supported-mappers) for supported mapper IDs.

### Adding a Mapper

Add the implementation and its tests to the applicable hardware-family package
under `pkg/mapper/mapperdb`. Name an implementation file
`mapperNNNN_name.go`, with a four-digit mapper number. Add its constructor to
`pkg/mapper/mapperdb/catalog.go`.

## Testing

### Unit Tests

```bash
make test
make test-coverage
go test ./pkg/controller -v
```

### Test ROMs

The 25 APU ROM fixtures run as part of `make test`. They check channel status,
frame timing, IRQ timing, and reset behavior. Their files and hashes are in
the repository, so tests do not download data:

```bash
go test -race -timeout 5m ./internal/testroms/apu -count=1
```

See the [APU fixture guide](../internal/testroms/apu/README.md) for result
protocols and the [audio review](audio-review.md) for accuracy limits.

The tracked nestest fixture validates CPU execution against a checked-in trace:

```bash
go test ./internal/testroms/nestest
```

`nestest_no_ppu.log` is the official nestest log without the PPU column. The
trailing `= XX` fields show the value that a read of the instruction operand
returns, which includes the open bus value for I/O registers. The trace read is
a real bus access and changes the open bus state.

The openbus fixture runs the PPU open-bus test ROM by blargg:

```bash
go test ./internal/testroms/openbus
```

The ROM reports its result in PRG RAM at $6000, a result of zero means passed.

Run the fixture through the command-line binary:

```bash
go run ./cmd/nesgoemu -c -t -e 0xc000 -s 0x0001 internal/testroms/nestest/nestest.nes > trace.log
```

## Debugging Tools

### Web Debugger

```bash
go run ./cmd/nesgoemu -d test_rom.nes
curl http://127.0.0.1:8080/cpu
curl http://127.0.0.1:8080/mapper
```

### CPU Tracing

```bash
go run ./cmd/nesgoemu -t test_rom.nes
go run ./cmd/nesgoemu -c -t test_rom.nes > trace.log
```

### Development Flags

```bash
go run ./cmd/nesgoemu -c test_rom.nes
go run ./cmd/nesgoemu -e 0x8000 test_rom.nes
go run ./cmd/nesgoemu -s 0x8100 test_rom.nes
```

See [usage.md](usage.md) and [advanced-usage.md](advanced-usage.md) for the full command-line reference.

## Code Standards

- Code formatted with `go fmt ./...`.
- Linter clean with `make lint`.
- Tests pass with `make test`.
- Public APIs are documented.
- Errors are handled or explicitly justified.
- Packages stay organized by NES hardware subsystem.
- Interfaces are used where they support testing or hardware component boundaries.

## Release Checks

Before tagging a release, run:

```bash
go fmt ./...
make lint
make test
go vet ./...
```

Snapshot and release builds use GoReleaser:

```bash
make release-snapshot
make release
```

`make release` expects the current git state and tag to be ready for publishing.

## Contributing

Pull request checklist:

- Branch is up to date with main.
- Tests pass with `make test`.
- Linter passes with `make lint`.
- Go files are formatted with `go fmt ./...`.
- New behavior has tests or a documented validation path.
- Commit messages are clear and scoped.

Focus on one feature or fix per pull request.

## Resources

- [NESDev Wiki](https://www.nesdev.org/wiki/Nesdev_Wiki): NES hardware reference.
- [Effective Go](https://go.dev/doc/effective_go): Go best practices.
- [golangci-lint](https://golangci-lint.run/): Go linter documentation.
