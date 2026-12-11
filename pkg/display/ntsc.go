package display

import (
	"math"

	"github.com/retroenv/nesgoemu/pkg/ppu/screen"
)

// The signal model follows the NESdev wiki page "NTSC video":
// https://www.nesdev.org/wiki/NTSC_video
//
// The page gives the signal levels, the square wave of each hue, the emphasis
// attenuation phases, 8 color generator clocks for each pixel, and 12 clocks for
// each subcarrier cycle. The decoder filters and the calibration values below are
// emulator choices.

const (
	pixelSamples      = 8  // color generator clocks for each PPU dot
	subcarrierSamples = 12 // color generator clocks for each subcarrier cycle

	// Terminated signal levels in volts for black ($0F) and white ($20). The
	// decoder maps them to 0 and 1.
	signalBlack = 0.312
	signalWhite = 1.100

	hueGray      = 0x0 // hue without modulation: the high level of the row
	hueLastColor = 0xc // last hue with a square wave
	hueDark      = 0xd // hue without modulation: the low level of the row
	hueBlackRow  = 1   // $xE and $xF use the low level of row 1, without emphasis

	pixelHueMask    = 0x0f
	pixelLevelShift = 4
	pixelLevelMask  = 3
	emphasisBits    = 3
)

// Terminated low and high levels in volts for each row (bits 5-4 of the color
// index), without and with emphasis attenuation.
var (
	signalLow            = [4]float32{0.228, 0.312, 0.552, 0.880}
	signalHigh           = [4]float32{0.616, 0.840, 1.100, 1.100}
	signalLowAttenuated  = [4]float32{0.192, 0.256, 0.448, 0.712}
	signalHighAttenuated = [4]float32{0.500, 0.676, 0.896, 0.896}
)

// emphasisHues holds, for each emphasis bit from PPUMASK bit 5 to bit 7, the hue
// whose square wave phase sets when the attenuator of the bit is active.
var emphasisHues = [emphasisBits]int{0xc, 0x4, 0x8}

// YUV to RGB conversion of the NESdev decoder example.
const (
	yuvRV = 1.139883
	yuvGU = -0.394642
	yuvGV = -0.580622
	yuvBU = 2.032062
)

// Decoder calibration. The values give the smallest RMS difference between
// decoded flat color fields and the default display palette of the PPU package,
// which Pally makes from a 2C02 signal model. The difference is 9.2 of 255 for
// the 64 colors without emphasis and 8.4 for all 512 pixel values. Calibration
// tests check that the differences stay below 9.5 and 8.7.
const (
	// chromaGain sets the saturation. A gain of 2 restores the amplitude of the
	// demodulated subcarrier, because the mean of sin² over a cycle is 0.5.
	chromaGain = 2 * 0.76

	// hueOffset moves the decoder reference phase, in samples. With 0.5, a
	// colorburst at hue 8 decodes on the -U axis. With 0.15, the decoder turns
	// the hues by 0.35 samples, which is 10.5 degrees.
	hueOffset = 0.15
)

// decodeWidths holds the box filter widths in samples of one signal path.
type decodeWidths struct {
	chroma int
	luma   int
}

// Box filter widths. A width of 12 samples removes the subcarrier and its
// harmonics. S-Video keeps luma and chroma apart, so a short luma filter keeps the
// detail. The composite luma filter is shorter than a subcarrier cycle, so a part
// of the subcarrier stays in the luma and shows as dots at color edges.
var (
	svideoWidths = decodeWidths{
		chroma: subcarrierSamples,
		luma:   4,
	}

	compositeWidths = decodeWidths{
		chroma: subcarrierSamples,
		luma:   8,
	}
)

// signalTables holds the precalculated signal of each pixel value.
type signalTables struct {
	// luma holds the mean level of each pixel value over a subcarrier cycle.
	luma [screen.PixelValues]float32
	// samples holds the 8 normalized samples of each pixel value for each of the
	// three subcarrier phases at the start of a dot.
	samples [screen.DotPhases][screen.PixelValues][pixelSamples]float32

	// uRef and vRef hold the decoder reference carriers for each subcarrier phase.
	uRef [subcarrierSamples]float32
	vRef [subcarrierSamples]float32
}

// yuvSum holds the luma and the demodulated chroma that a pixel adds to the
// filter windows of an output column.
type yuvSum struct {
	y, u, v float32
}

// rgbSum holds the RGB signal that a pixel adds to an output column, before the
// conversion to linear light. The YUV to RGB conversion is linear, so the sums
// of the pixels give the RGB signal of the column.
type rgbSum struct {
	r, g, b float32
}

// Each output column uses the filter windows of the pixel it is in, the pixel
// before, and the pixel after. The widest window has 12 samples and a pixel has
// 8 samples, so no window reaches other pixels.
const (
	neighborPixels = 3                  // pixel before, pixel, and pixel after
	pixelBlank     = screen.PixelValues // index of the blank signal outside the line
)

// ntscDecoder converts lines of pixel values to linear RGB rows of Width columns.
type ntscDecoder struct {
	// sums holds, for each output column of a pixel, each subcarrier phase at the
	// start of the pixel, and each neighbor pixel, the RGB signal that each pixel
	// value adds to the column.
	sums *[Scale][screen.DotPhases][neighborPixels][screen.PixelValues + 1]rgbSum
}

// decodeWindows holds the luma and chroma filter windows of one output column of
// a pixel, in samples from the start of the pixel.
type decodeWindows struct {
	widths      decodeWidths
	lumaStart   int
	chromaStart int
	svideo      bool
}

func newSignalTables() *signalTables {
	initTables()

	tables := &signalTables{}
	for pixel := range screen.PixelValues {
		value := uint16(pixel)
		for dotPhase := range screen.DotPhases {
			start := dotPhase * pixelSamples
			for sample := range pixelSamples {
				tables.samples[dotPhase][pixel][sample] = normalizedSignal(value, start+sample)
			}
		}

		var sum float32
		for phase := range subcarrierSamples {
			sum += normalizedSignal(value, phase)
		}

		tables.luma[pixel] = sum / subcarrierSamples
	}

	for phase := range subcarrierSamples {
		angle := 2 * math.Pi * (float64(phase) - hueOffset) / subcarrierSamples
		tables.uRef[phase] = float32(math.Cos(angle))
		tables.vRef[phase] = float32(-math.Sin(angle))
	}

	return tables
}

// newNTSCDecoder returns a decoder with the tables of the sums of each pixel value.
func newNTSCDecoder(tables *signalTables, svideo bool) *ntscDecoder {
	widths := compositeWidths
	if svideo {
		widths = svideoWidths
	}

	sums := &[Scale][screen.DotPhases][neighborPixels][screen.PixelValues + 1]rgbSum{}
	for column := range Scale {
		// The window starts are in samples from the start of the pixel.
		center := (float64(column) + 0.5) * pixelSamples / Scale
		win := decodeWindows{
			widths:      widths,
			lumaStart:   int(math.Floor(center - float64(widths.luma)/2 + 0.5)),
			chromaStart: int(math.Floor(center - float64(widths.chroma)/2 + 0.5)),
			svideo:      svideo,
		}

		for dotPhase := range screen.DotPhases {
			for neighbor := range neighborPixels {
				for pixel := range screen.PixelValues {
					yuv := win.neighborSum(tables, pixel, dotPhase, neighbor)
					sums[column][dotPhase][neighbor][pixel] = rgbSum{
						r: yuv.y + yuvRV*yuv.v,
						g: yuv.y + yuvGU*yuv.u + yuvGV*yuv.v,
						b: yuv.y + yuvBU*yuv.u,
					}
				}
			}
		}
	}

	return &ntscDecoder{sums: sums}
}

// neighborSum returns the sums that a pixel value adds to the windows, for a
// neighbor pixel (0 before, 1 the pixel, 2 after) and the subcarrier phase at
// the start of the pixel.
func (win decodeWindows) neighborSum(tables *signalTables, pixel, dotPhase, neighbor int) yuvSum {
	neighborPhase := (dotPhase + neighbor + screen.DotPhases - 1) % screen.DotPhases
	startPhase := neighborPhase * pixelSamples % subcarrierSamples
	firstSample := (neighbor - 1) * pixelSamples
	lumaScale := 1 / float32(win.widths.luma)
	chromaScale := chromaGain / float32(win.widths.chroma)
	luma := tables.luma[pixel]

	var sum yuvSum
	for sample, level := range tables.samples[neighborPhase][pixel] {
		chroma := level
		if win.svideo {
			chroma = level - luma
			level = luma
		}

		position := firstSample + sample
		if position >= win.lumaStart && position < win.lumaStart+win.widths.luma {
			sum.y += level * lumaScale
		}

		if position >= win.chromaStart && position < win.chromaStart+win.widths.chroma {
			phase := (startPhase + sample) % subcarrierSamples
			sum.u += chroma * tables.uRef[phase] * chromaScale
			sum.v += chroma * tables.vRef[phase] * chromaScale
		}
	}

	return sum
}

// decodeLine converts a line of pixel values to linear RGB. The dot phase is the
// PPU dot counter modulo 3 at the first pixel of the line.
func (dec *ntscDecoder) decodeLine(pixels []uint16, dotPhase uint8, row []float32) {
	// The line has a blank pixel on each side.
	var line [screen.Width + 2]uint16
	line[0] = pixelBlank
	for index, pixel := range pixels[:screen.Width] {
		line[index+1] = pixel & (screen.PixelValues - 1)
	}

	line[screen.Width+1] = pixelBlank

	row = row[:Width*channels]
	phase := int(dotPhase)

	for pixel := range screen.Width {
		before := line[pixel]
		value := line[pixel+1]
		after := line[pixel+2]
		out := row[pixel*Scale*channels : (pixel+1)*Scale*channels : (pixel+1)*Scale*channels]

		for column := range Scale {
			sums := &dec.sums[column][phase]
			a := &sums[0][before]
			b := &sums[1][value]
			c := &sums[2][after]
			rgb := out[column*channels : column*channels+channels : column*channels+channels]
			rgb[0] = linearizeSignal(a.r + b.r + c.r)
			rgb[1] = linearizeSignal(a.g + b.g + c.g)
			rgb[2] = linearizeSignal(a.b + b.b + c.b)
		}

		phase++
		if phase == screen.DotPhases {
			phase = 0
		}
	}
}

// normalizedSignal returns the signal of a pixel value at a color generator
// phase. Black is 0 and white is 1.
func normalizedSignal(pixel uint16, phase int) float32 {
	hue := int(pixel & pixelHueMask)
	level := int(pixel>>pixelLevelShift) & pixelLevelMask
	emphasis := int(pixel >> screen.PixelEmphasisShift)

	if hue > hueDark {
		level = hueBlackRow
	}

	high := hue == hueGray || (hue <= hueLastColor && inColorPhase(hue, phase))

	attenuated := false
	if hue <= hueDark {
		for bit, emphasisHue := range emphasisHues {
			if emphasis&(1<<bit) != 0 && inColorPhase(emphasisHue, phase) {
				attenuated = true
			}
		}
	}

	var volts float32
	switch {
	case high && attenuated:
		volts = signalHighAttenuated[level]
	case high:
		volts = signalHigh[level]
	case attenuated:
		volts = signalLowAttenuated[level]
	default:
		volts = signalLow[level]
	}

	return (volts - signalBlack) / (signalWhite - signalBlack)
}

// inColorPhase reports whether the square wave of a hue is high at a phase.
func inColorPhase(hue, phase int) bool {
	return (hue+phase)%subcarrierSamples < subcarrierSamples/2
}
