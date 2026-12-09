package ppu

import (
	"image"

	"github.com/retroenv/nesgoemu/pkg/ppu/renderstate"
	"github.com/retroenv/nesgoemu/pkg/ppu/screen"
	"github.com/retroenv/retrogolib/arch/system/nes"
	"github.com/retroenv/retrogolib/arch/system/nes/register"
)

// Image returns the rendered image to display.
func (p *PPU) Image() *image.RGBA {
	return p.screen.Image()
}

// Step executes PPU cycles.
func (p *PPU) Step(cycles int) {
	p.openBus.Tick(cycles)

	for range cycles {
		p.step()
	}
}

func (p *PPU) step() {
	p.nmi.Trigger(p.bus.CPU)
	rendering := p.mask.RenderBackground() || p.mask.RenderSprites()
	p.renderState.TickRendering(rendering)
	cycle := p.renderState.Cycle()
	scanLine := p.renderState.ScanLine()
	p.advanceDotPhase(cycle, scanLine)
	p.renderBackdrop(cycle, scanLine, rendering)

	if p.ticker != nil {
		p.ticker.TickPPU(cycle, scanLine, rendering)
	}

	if rendering {
		p.renderBackground(cycle, scanLine)
		// sprite evaluation occurs if either the sprite layer or background layer is enabled
		renderLine := scanLine < renderstate.VisibleScanlines || scanLine == renderstate.PreRenderScanline
		if cycle >= 257 && cycle <= 320 && renderLine {
			p.sprites.Render()
		}
	}

	if cycle != 1 {
		return
	}

	switch scanLine {
	case 241:
		// the vertical blank flag of the PPU is set at tick 1 (the second tick) of scanline 241,
		// where the vertical blank NMI also occurs
		p.screen.FinishRendering()
		p.probeFinish()
		if p.frameObserver != nil {
			p.frameObserver(p.screen.Frame())
		}

		p.nmi.SetOccurred(true)

	case renderstate.PreRenderScanline:
		p.nmi.SetOccurred(false)
		p.status.SetSpriteOverflow(false)
		p.status.SetSpriteZeroHit(false)
	}
}

func (p *PPU) renderBackground(cycle, scanLine int) {
	preLine := scanLine == renderstate.PreRenderScanline
	visibleLine := scanLine < renderstate.VisibleScanlines
	renderLine := preLine || visibleLine

	// cycle 0 is an idle cycle
	preFetchCycle := cycle >= renderstate.FirstBackgroundPrefetchDot && cycle <= renderstate.LastBackgroundPrefetchDot
	visibleCycle := cycle >= renderstate.FirstVisibleDot && cycle <= renderstate.LastVisibleDot
	fetchCycle := preFetchCycle || visibleCycle

	if visibleLine && visibleCycle {
		p.renderPixel()
	}

	if renderLine && fetchCycle {
		p.tiles.FetchCycle(cycle)
	}

	if preLine && cycle >= 280 && cycle <= 304 {
		p.addressing.CopyY()
	}

	if renderLine && lineUpdateCycles[cycle] {
		p.renderLine(cycle, fetchCycle)
	}
}

func (p *PPU) renderLine(cycle int, fetchCycle bool) {
	if fetchCycle && cycle%8 == 0 {
		p.addressing.IncrementX()
	}

	if cycle == 256 {
		p.addressing.IncrementY()
	}

	// Only the sprite fetch phases and the final two reads use this address.
	if !lineReadCycles[cycle] {
		return
	}

	// Bits 0-11 select the nametable and tile. Fine Y must not enter this address.
	// https://www.nesdev.org/wiki/PPU_scrolling#Tile_and_attribute_fetching
	address := p.addressing.Address()
	if cycle == 257 {
		// The multiplexed bus keeps the old low byte while horizontal reload
		// changes the high address bits for the first sprite nametable fetch.
		// https://www.nesdev.org/wiki/PPU_rendering#Cycles_257-320
		// https://www.nesdev.org/wiki/PPU_programmer_reference
		low := address & 0xFF
		p.addressing.CopyX()
		reloadedAddress := p.addressing.Address()
		address = reloadedAddress&0xFF00 | low
	}

	// Each sprite slot has two unused nametable reads before its pattern reads.
	// The PPU reuses its background fetch sequence for sprite fetches, so the
	// nametable phases still occur even though the sprite does not use their data.
	// The read starts are 257/259, 265/267, ... , 313/315. The modulo test
	// selects phases 1 and 3 in each of the eight sprite slots on dots 257-320.
	// Dots 337 and 339 start two more nametable reads at the end of the line.
	// A read occupies two dots; this emulator performs it on the first dot.
	// The values are unused, but the cartridge must observe the transactions.
	// The final two reads use the next line's first tile-fetch address.
	// A mapper can count these reads even though they do not supply a pixel.
	// renderBackground calls this only on visible and pre-render lines, and step
	// calls renderBackground only when background or sprite rendering is enabled.
	// https://www.nesdev.org/wiki/PPU_rendering#Cycles_257-320
	// https://www.nesdev.org/wiki/PPU_rendering#Cycles_337-340
	nameTableAddress := nes.NameTableStart | (address & 0x0FFF)
	p.memory.Read(nameTableAddress)
}

func (p *PPU) renderPixel() {
	var backgroundColor, spriteColor byte
	if p.mask.RenderBackground() {
		backgroundColor = p.tiles.BackgroundPixel(p.fineX)
	}

	var spritePriority, spriteZeroHit bool
	if p.mask.RenderSprites() {
		spritePriority, spriteZeroHit, spriteColor = p.sprites.Pixel()
	}

	x := p.renderState.Cycle() - 1
	if x < 8 {
		if !p.mask.RenderBackgroundLeft() {
			backgroundColor = 0
		}

		if !p.mask.RenderSpritesLeft() {
			spriteColor = 0
		}
	}

	hasBackground := backgroundColor%4 != 0
	hasSprite := spriteColor%4 != 0
	var paletteIndex byte

	switch {
	case !hasBackground && hasSprite:
		paletteIndex = spriteColor | 0x10

	case hasBackground && !hasSprite:
		paletteIndex = backgroundColor

	case hasBackground && hasSprite:
		if spriteZeroHit && x < 255 {
			p.status.SetSpriteZeroHit(true)
		}

		if spritePriority {
			paletteIndex = spriteColor | 0x10
		} else {
			paletteIndex = backgroundColor
		}
	}

	colorIndex := p.palette.Read(uint16(paletteIndex))
	colorIndex = p.maskPaletteColor(colorIndex)
	emphasis := p.emphasis()
	y := p.renderState.ScanLine()
	p.screen.SetPixel(x, y, colorIndex, emphasis, p.displayColor(colorIndex, emphasis))
	p.probePixel(x, y, colorIndex, emphasis)
}

// renderBackdrop draws a forced-blank pixel from palette RAM, with emphasis.
// It does not read cartridge memory.
func (p *PPU) renderBackdrop(cycle, scanLine int, rendering bool) {
	if rendering || scanLine >= Height || cycle < 1 || cycle > Width {
		return
	}

	// During forced blank, a palette address in v selects the output color.
	// https://www.nesdev.org/wiki/PPU_rendering#Rendering_disabled
	address := p.addressing.Address() & nes.PPUAddressMask
	if address < register.PALETTE_START {
		address = 0
	}

	x := cycle - 1
	colorIndex := p.maskPaletteColor(p.palette.Read(address))
	emphasis := p.emphasis()
	p.screen.SetPixel(x, scanLine, colorIndex, emphasis, p.displayColor(colorIndex, emphasis))
	p.probeBackdrop(x, scanLine, colorIndex, emphasis)
}

// advanceDotPhase counts the PPU dots modulo 3 and records the count at the first
// visible dot of each line. A PPU dot is 8 color generator clocks and a subcarrier
// cycle is 12 clocks, so the subcarrier phase at a dot repeats every 3 dots.
// https://www.nesdev.org/wiki/NTSC_video
func (p *PPU) advanceDotPhase(cycle, scanLine int) {
	p.dotPhase++
	if p.dotPhase == screen.DotPhases {
		p.dotPhase = 0
	}

	if cycle == renderstate.FirstVisibleDot && scanLine < Height {
		p.screen.SetLinePhase(scanLine, p.dotPhase)
	}
}
