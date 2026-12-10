# nesgoemu

[![CI](https://github.com/retroenv/nesgoemu/actions/workflows/go.yaml/badge.svg?branch=main)](https://github.com/retroenv/nesgoemu/actions/workflows/go.yaml)
[![Codecov](https://codecov.io/gh/retroenv/nesgoemu/graph/badge.svg)](https://codecov.io/gh/retroenv/nesgoemu)
[![Release](https://img.shields.io/github/v/release/retroenv/nesgoemu)](https://github.com/retroenv/nesgoemu/releases/latest)
[![Go Reference](https://pkg.go.dev/badge/github.com/retroenv/nesgoemu.svg)](https://pkg.go.dev/github.com/retroenv/nesgoemu)
[![License](https://img.shields.io/github/license/retroenv/nesgoemu)](LICENSE)
![LLM assisted: human reviewed](https://img.shields.io/badge/LLM%20assisted-human%20reviewed-6f42c1)

A pure Go Nintendo Entertainment System emulator with SDL3 or SDL2 graphics and audio,
headless execution, CPU tracing, and HTTP debugging.

## Features

* **NES emulation** - Emulates the CPU, graphics, controllers, memory, and common cartridge mappers
* **Audio** - Emulates the APU sound channels and plays them through SDL3 or SDL2
* **CRT display filters** - Shows scanlines and a color mask by default, with NTSC S-Video and composite modes
* **Graphical and headless modes** - Runs interactively through SDL3 or SDL2, or without a window for automation
* **Development tools** - Provides CPU tracing, execution control, and an HTTP debugger
* **MCP server** - Drives the emulator headless from an AI agent over the Model Context Protocol
* **Portable builds** - Builds without CGO for Linux, macOS, and Windows

## Supported Mappers

ROM header support is separate from mapper execution. The table links to mapper
documentation where available.

### iNES 1.0

<table>
  <tbody>
    <tr>
      <td><a href="https://www.nesdev.org/wiki/NROM">000 NROM</a></td>
      <td><a href="https://www.nesdev.org/wiki/MMC1">001 MMC1</a></td>
      <td><a href="https://www.nesdev.org/wiki/UxROM">002 UxROM OR</a></td>
      <td><a href="https://www.nesdev.org/wiki/CNROM">003 CNROM</a></td>
      <td><a href="https://www.nesdev.org/wiki/MMC3">004 MMC3</a></td>
    </tr>
    <tr>
      <td><a href="https://www.nesdev.org/wiki/AxROM">007 AxROM</a></td>
      <td><a href="https://www.nesdev.org/wiki/UNROM_512">030 UNROM-512</a></td>
      <td><a href="https://www.nesdev.org/wiki/INES_Mapper_034">034 BNROM / NINA-001</a></td>
      <td><a href="https://www.nesdev.org/wiki/GxROM">066 GxROM</a></td>
      <td><a href="https://www.nesdev.org/wiki/INES_Mapper_071">071 Camerica</a></td>
    </tr>
    <tr>
      <td><a href="https://www.nesdev.org/wiki/NINA-003-006">079 NINA-003/006</a></td>
      <td><a href="https://www.nesdev.org/wiki/INES_Mapper_094">094 UN1ROM</a></td>
      <td><a href="https://www.nesdev.org/wiki/GTROM">111 GTROM</a></td>
      <td><a href="https://www.nesdev.org/wiki/INES_Mapper_180">180 UxROM AND</a></td>
      <td><a href="https://www.nesdev.org/wiki/INES_Mapper_232">232 Camerica Quattro</a></td>
    </tr>
  </tbody>
</table>

### NES 2.0

<table>
  <tbody>
    <tr>
      <td>128 MXM-1 (Bad Apple Ultimate NES Demake, N8 Pro)</td>
      <td>220 MXM-0 (House of Truth, N8 PRO)</td>
      <td><a href="https://www.nesdev.org/wiki/NES_2.0_Mapper_682">682 Rainbow</a></td>
    </tr>
    <tr>
      <td>800 MXM-1 (Former Dawn Demo v3.2)</td>
      <td>801 MXM-1 (Former Dawn Hover Boots Demo)</td>
      <td></td>
    </tr>
  </tbody>
</table>

## Quick Start

### Installation

Download a binary for Linux, macOS, or Windows from
[Releases](https://github.com/retroenv/nesgoemu/releases), or install from
source with Go 1.25 or newer:

```bash
go install github.com/retroenv/nesgoemu/cmd/nesgoemu@latest
```

GUI mode requires SDL3 or SDL2 runtime libraries. It uses SDL3 first and SDL2 if SDL3 does not start. See the [GUI setup guide](docs/gui.md)
for platform-specific installation instructions. Console mode does not require SDL.

### Basic Usage

Run an iNES ROM with the default graphical interface:

```bash
nesgoemu game.nes
```

Run without the graphical interface:

```bash
nesgoemu -c game.nes
```

See the [usage guide](docs/usage.md) for command-line options and controls,
the [advanced usage guide](docs/advanced-usage.md) for tracing and debugging,
the [debug printing guide](docs/debug-printing.md) for program text output,
the [MCP server guide](docs/mcp.md) to control the emulator from an AI agent,
and the [architecture guide](docs/architecture.md) for internals.
