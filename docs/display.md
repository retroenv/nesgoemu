# Display

The display palette converts the PPU color index and the PPUMASK emphasis bits
to RGB. It does not change palette RAM. The default palette is the
`2C02_default.pal` example of [Pally](https://github.com/Gumball2415/pally),
revision `9635e9b`. Pally makes this palette from a 2C02 NTSC signal model. It
has explicit RGB values for all eight emphasis values. Its license is in
[pkg/ppu/palettes/LICENSE.md](../pkg/ppu/palettes/LICENSE.md).

A 1536-byte `.pal` file supplies 64 colors for each of the eight emphasis
values. A 192-byte file supplies only 64 colors. For this size, the emulator
calculates the emphasis colors: each emphasis bit multiplies the two other
channels by 3/4. This is an approximation. The palette also applies to the MCP
palette and nametable views. The `ppu.RGB` function uses the default palette.

`pkg/display` filters the GUI picture. The PPU sends the pixel values and the
line phases of each finished frame to the filter. The `svideo` and `composite`
modes make the NES PPU signal from the color index and the emphasis bits of each
pixel, and decode it. The signal levels and the hue phases come from the NESdev
wiki page [NTSC video](https://www.nesdev.org/wiki/NTSC_video). In `svideo`
mode, luma and chroma stay separate, so edges between grays have no false
colors. In `composite` mode, chroma mixes with luma.

The scanlines and the mask follow the method of the public domain CRT shader of
Timothy Lottes. They remove light, and a brightness boost replaces it. Dark and
middle colors keep their mean brightness. Bright colors clip and become darker:
white keeps about 73% of its light.

With a filter, the window shows the picture at 3 times the NES resolution: 768
by 720 pixels. Without a filter, the window is 512 by 480 pixels. The filter
runs on its own goroutine and divides each frame between worker goroutines. The
emulation does not wait for it.
