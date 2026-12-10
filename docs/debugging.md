# Debugging

Tools to examine a ROM while it runs.

## CPU Trace

`-t` prints each CPU instruction. Use console mode to write the trace to a file:

```bash
nesgoemu -t game.nes
nesgoemu -c -t game.nes > trace.log
```

## Start and Stop Addresses

`-e` starts the CPU at an address. `-s` stops the emulator at an address. The
values are decimal or have a Go prefix, for example `0x8000`.

```bash
nesgoemu -e 0x8000 -s 0x8100 game.nes
```

## Web Debugger

`-d` starts an HTTP server that shows the emulator state as JSON. `-a` sets the
address. The default address is `127.0.0.1:8080`.

```bash
nesgoemu -d game.nes
curl http://127.0.0.1:8080/cpu
```

| Endpoint | Content |
| --- | --- |
| `/cpu` | CPU registers, flags, cycles, and interrupt state |
| `/mapper` | Mapper state |
| `/ppu/mirrormode` | Nametable mirror mode |
| `/ppu/nametables` | PPU nametables |
| `/ppu/palette` | PPU palette |

The `/cpu/pause` endpoint exists, but it does nothing yet.

## Debug Printing

A program can print text and values through the addresses `$401B` and `$401C`.
See [debug-printing.md](debug-printing.md).

## MCP Server

An AI agent can run the emulator, press buttons, and read the memory and the
screen. See [mcp.md](mcp.md).

## Automated Runs

Console mode runs without a window. This script runs each ROM in a folder for
at most 30 seconds and writes a trace for each ROM:

```bash
#!/usr/bin/env bash
set -euo pipefail

mkdir -p logs

for rom in *.nes; do
    if timeout 30s nesgoemu -c -t "${rom}" > "logs/${rom%.nes}.log" 2>&1; then
        echo "PASS ${rom}"
    else
        echo "FAIL ${rom}"
    fi
done
```
