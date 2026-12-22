# Usage

nesgoemu runs iNES ROM files from the command line.

## Quick Start

```bash
nesgoemu game.nes        # run with the GUI
nesgoemu -c game.nes     # run without the GUI (console mode)
nesgoemu -m game.nes     # run without sound
```

The window and the sound need SDL. See [install.md](install.md). Console mode
runs without a window and without SDL, for example for tests and traces.

## Controls

| Key | NES button |
| --- | --- |
| Arrow keys | D-pad |
| `Z` | A |
| `X` | B |
| `Enter` | Start |
| `Backspace` | Select |

## Options

Run `nesgoemu -h` to show all options.

| Option | Description |
| --- | --- |
| **Display** | |
| `-c` | Console mode: run without the GUI. |
| `-filter mode` | Display filter: `none`, `crt`, `svideo` or `composite`. The default is `crt`. |
| `-blend` | Blend each frame with the frame before it. This removes flicker. It is on by default; `-blend=false` turns it off. It has no effect with `-filter none`. |
| `-palette file` | Load an RGB `.pal` file of 192 or 1536 bytes. |
| **Audio** | |
| `-m` | Mute the audio output. |
| `-wav file` | Write the audio to a new WAV file. A failed or interrupted recording removes the file. |
| `-audio-frames n` | Number of sample frames to write with `-wav`. The default is 441000 (10 seconds). |
| **Execution** | |
| `-e address` | Start the CPU at this address, up to `0xffff`. |
| `-s address` | Stop the execution at this address, up to `0xffff`. |
| `-t` | Print a CPU trace. |
| **Debugging** | |
| `-d` | Start the web debugger. |
| `-a address` | Listening address of the web debugger. The default is `127.0.0.1:8080`. |
| **Output** | |
| `-features` | Add the used hardware features to the run summary. |
| `-no-printf` | Ignore program text output to `$401B` and `$401C`. |
| `-no-summary` | Do not print the run summary. |

For tracing, the web debugger, and automated runs, see
[debugging.md](debugging.md).

## Display

The GUI shows the picture through a display filter:

| Mode | Picture |
| --- | --- |
| `crt` | Scanlines and an aperture grille mask. This is the default. |
| `svideo` | A decoded NTSC S-Video signal with scanlines and the mask. |
| `composite` | A decoded NTSC composite signal with scanlines and the mask. Edges have color fringes. |
| `none` | The plain RGB colors. |

```bash
nesgoemu -filter svideo game.nes
```

Some programs show a color on even frames and a different color on odd frames.
On a CRT, the two colors mix. In an emulator, they flicker. The `-blend` option
shows the mean light of each frame and the frame before it, so these areas show
one steady color. Shadows and portraits in MXM demos use this method. Frame
blending is on by default and works with all filter modes except `none`.
Frame blending also makes fast movement less sharp. To turn it off:

```bash
nesgoemu -blend=false game.nes
```

The filter applies to the GUI only. MCP screenshots, frame captures, and the
debugger show the unfiltered picture.

The `-palette` option changes the RGB colors of the GUI, the MCP screenshots,
and the frame captures. The `svideo` and `composite` filters do not use the
palette, because they make the colors from the NTSC signal.

## Audio

GUI mode plays the sound through SDL3, or SDL2 if SDL3 does not start. Console
mode does not play sound. If the system has no audio device, use `-m`.
Otherwise, the emulator stops with an error message.

Record ten seconds of audio from power-on, without an audio device:

```bash
nesgoemu -wav capture.wav -audio-frames 441000 game.nes
```

The output is a mono 16-bit WAV file at 44100 Hz. The output file must not
exist. The recording uses emulated time, with no controller input and no
battery save.

## Saves

For a game with battery-backed RAM, the emulator keeps the save data in a file
next to the ROM. The file name is the ROM file name plus `.sav`, for example
`game.nes.sav`. The emulator loads the file when it starts and writes it when it
stops.

## Run Summary

The emulator prints a summary when it stops. The summary shows the ROM details
and the SDL libraries that the GUI and the audio output used. Add `-features` to
show the hardware features that the program used, with an `x` mark:

```text
Run summary
  Mapper:     682 - Rainbow
  Submapper:  0
  PRG ROM:    512 KB
  CHR ROM:    0 bytes
  PRG RAM:    32 KB
  CHR RAM:    32 KB
  Mirroring:  horizontal
  Battery:    no
  GUI:        sdl3 3.4.2
  Audio:      sdl3 3.4.2

PPU features
  [x] Background rendering
  [x] Sprite rendering
  [ ] 8x16 sprites
```

The `Submapper` line shows only for a NES 2.0 header. The `GUI` and `Audio`
lines do not show in console mode. If SDL2 started because SDL3 failed, the
line ends with `(fallback, ...)` and the reason.
