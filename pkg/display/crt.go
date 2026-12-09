package display

import (
	"math"
	"sync"

	"github.com/retroenv/nesgoemu/pkg/ppu/screen"
)

// The CRT stage follows the method of the public domain CRT shader by Timothy
// Lottes: Gaussian scanlines, a Gaussian pixel kernel, and a color mask,
// calculated in linear light with the sRGB transfer function. The sharpness values and the mask gains are the
// shader defaults.
//
// The stage differs from the shader defaults:
//   - It uses the aperture grille mask of the shader (shadowMask 2) instead of the
//     default mask. The grille has a period of 3 columns, which is Scale, so each
//     PPU pixel gets one full red, green, and blue triad.
//   - It uses 3 pixel taps on the center line instead of 5. With hardPix, the two
//     outer taps have at most 0.26% of the kernel weight.
//   - It calculates the brightness boost from the scanlines and the mask instead
//     of the default boost of 1. With a boost of 1, the scanlines and the mask
//     make a flat picture about 37% darker.
//   - It has no bloom and no screen curve. The stage runs on the CPU, and these
//     features add work to each output pixel. Their cost was not measured.
// https://github.com/libretro/glsl-shaders/blob/master/crt/shaders/crt-lottes.glsl

const (
	// hardScan sets the scanline sharpness: the weight of a line is 2^(hardScan*d²)
	// at a distance d from the line center, in lines.
	hardScan = -8.0
	// hardPix sets the pixel sharpness, the same as hardScan in pixels.
	hardPix = -3.0

	// maskDark and maskLight are the channel gains of the aperture grille. Each
	// output column lets one channel through with maskLight.
	maskDark  = 0.5
	maskLight = 1.5

	// The sRGB transfer function converts between the encoded RGB values and
	// linear light, as in the default path of the shader.
	srgbLinearLimit  = 0.04045   // encoded values up to this use the linear segment
	srgbEncodedLimit = 0.0031308 // linear values below this use the linear segment
	srgbSlope        = 12.92
	srgbOffset       = 0.055
	srgbGamma        = 2.4

	channels = 3 // red, green, blue

	// kernelTaps is the number of source pixels or lines that an output pixel uses.
	kernelTaps = 3

	linearizeSteps = 1 << 10 // resolution of the signal to linear light table

	// The encode table uses the exponent and the high mantissa bits of a float32
	// as index. This gives the same relative resolution to dark and bright values.
	float32MantissaBits = 23
	float32ExponentBias = 127
	encodeMantissaBits  = 8
	encodeShift         = float32MantissaBits - encodeMantissaBits
	encodeMinExponent   = float32ExponentBias - 20 // smaller values encode to 0
	encodeIndexBase     = encodeMinExponent << encodeMantissaBits
	encodeEntries       = (float32ExponentBias - encodeMinExponent) << encodeMantissaBits
)

// The lookup tables are built once by initTables. A call at package load would
// slow the start of every program that imports the package.
var (
	tablesOnce sync.Once

	// linearBytes converts an encoded byte to linear light.
	linearBytes [256]float32

	// linearSignal converts a clamped decoder output to linear light.
	linearSignal [linearizeSteps + 1]float32

	// encodedBytes converts linear light to an encoded byte. Each entry holds the
	// value at the center of its range of float32 values. The last entry holds
	// the value of 1 and larger values.
	encodedBytes [encodeEntries + 1]uint8

	// blackRow is a linear RGB row outside of the picture.
	blackRow []float32

	// scanWeights holds, for each of the Scale output rows of a line, the weights
	// of the line before, the line, and the line after.
	scanWeights [Scale][kernelTaps]float32

	// pixelWeights holds, for each of the Scale output columns of a pixel, the
	// normalized weights of the pixel before, the pixel, and the pixel after.
	pixelWeights [Scale][kernelTaps]float32

	// brightBoost multiplies all output values. It is the inverse of the mean light
	// that the scanlines and the mask let through, so a flat color that does not
	// clip keeps its mean light. A channel above about 170 of 255 clips and loses
	// light. White keeps about 73% of its light. TestBrightBoostClipping checks
	// these values.
	brightBoost float32

	// grilleWeights holds, for each output row of a line, each column of a mask
	// triad, and each channel, the weights of the 3 source lines multiplied by the
	// mask gain and the brightness boost.
	grilleWeights [Scale][channels][channels][kernelTaps]float32

	// maskRow holds the aperture grille gain of each channel of an output row,
	// with the brightness boost.
	maskRow [Width * channels]float32
)

// expandTable holds, for each output column of a pixel, each tap of the pixel
// kernel, and each pixel value, the linear color of the value multiplied by the
// weight of the tap. The last pixel value is the black outside of the picture.
type expandTable [Scale][kernelTaps][screen.PixelValues + 1][channels]float32

// newExpandTable returns the expand table of linear display colors.
func newExpandTable(colors *[screen.PixelValues][channels]float32) *expandTable {
	initTables()

	table := &expandTable{}
	for column := range Scale {
		for tap, weight := range pixelWeights[column] {
			for pixel, color := range colors {
				for channel, value := range color {
					table[column][tap][pixel][channel] = weight * value
				}
			}
		}
	}

	return table
}

// initTables builds the lookup tables. It is safe to call more than once and
// from more than one goroutine. The filter constructors call it.
func initTables() {
	tablesOnce.Do(buildTables)
}

// buildTables fills the lookup tables.
func buildTables() {
	for value := range linearBytes {
		linearBytes[value] = float32(srgbToLinear(float64(value) / 255))
	}

	for step := range linearSignal {
		linearSignal[step] = float32(srgbToLinear(float64(step) / linearizeSteps))
	}

	for index := range encodedBytes {
		bits := uint32(index+encodeIndexBase)<<encodeShift | 1<<(encodeShift-1)
		linear := float64(math.Float32frombits(bits))
		encodedBytes[index] = uint8(math.Round(linearToSRGB(min(linear, 1)) * 255))
	}

	blackRow = make([]float32, Width*channels)
	scanWeights = kernelWeights(hardScan, false)
	pixelWeights = kernelWeights(hardPix, true)
	brightBoost = 1 / (meanScanWeight() * (maskLight + (channels-1)*maskDark) / channels)

	for column := range Width {
		for channel := range channels {
			gain := float32(maskDark)
			if column%channels == channel {
				gain = maskLight
			}

			maskRow[column*channels+channel] = gain * brightBoost
		}
	}

	for subRow := range Scale {
		for column := range channels {
			for channel := range channels {
				for tap := range kernelTaps {
					weight := scanWeights[subRow][tap] * maskRow[column*channels+channel]
					grilleWeights[subRow][column][channel][tap] = weight
				}
			}
		}
	}
}

// expandPixels converts a line of pixel values to a linear RGB row of Width
// columns with the Gaussian pixel kernel.
func expandPixels(table *expandTable, pixels []uint16, row []float32) {
	// The line has a black pixel on each side.
	var line [screen.Width + 2]uint16
	line[0] = screen.PixelValues
	for index, pixel := range pixels[:screen.Width] {
		line[index+1] = pixel & (screen.PixelValues - 1)
	}

	line[screen.Width+1] = screen.PixelValues

	row = row[:Width*channels]
	for pixel := range screen.Width {
		before := line[pixel]
		value := line[pixel+1]
		after := line[pixel+2]
		out := row[pixel*Scale*channels : (pixel+1)*Scale*channels : (pixel+1)*Scale*channels]

		for column := range Scale {
			taps := &table[column]
			a := &taps[0][before]
			b := &taps[1][value]
			c := &taps[2][after]
			rgb := out[column*channels : column*channels+channels : column*channels+channels]
			rgb[0] = a[0] + b[0] + c[0]
			rgb[1] = a[1] + b[1] + c[1]
			rgb[2] = a[2] + b[2] + c[2]
		}
	}
}

// composeLine writes the Scale output rows of a source line from the linear RGB
// rows of the source lines. The lines array holds the line before, the line, and
// the line after. It loads each source value once for all output rows.
func composeLine(lines [kernelTaps][]float32, dst [Scale][]uint8) {
	before := lines[0][:Width*channels]
	center := lines[1][:Width*channels]
	after := lines[2][:Width*channels]
	dst0 := dst[0][:Width*bytesPerPixel]
	dst1 := dst[1][:Width*bytesPerPixel]
	dst2 := dst[2][:Width*bytesPerPixel]

	for column := range Width {
		index := column * channels
		b := before[index : index+channels : index+channels]
		c := center[index : index+channels : index+channels]
		a := after[index : index+channels : index+channels]
		pixel := column * bytesPerPixel
		out0 := dst0[pixel : pixel+channels : pixel+channels]
		out1 := dst1[pixel : pixel+channels : pixel+channels]
		out2 := dst2[pixel : pixel+channels : pixel+channels]
		triad := column % channels
		w0 := &grilleWeights[0][triad]
		w1 := &grilleWeights[1][triad]
		w2 := &grilleWeights[2][triad]

		// The first output row skips the line after and the last output row skips
		// the line before. Their weight is 2^(hardScan*16/9), about 0.00005, which
		// changes an output byte by at most 1.
		for channel := range channels {
			vb := b[channel]
			vc := c[channel]
			va := a[channel]
			out0[channel] = encodeLinear(w0[channel][0]*vb + w0[channel][1]*vc)
			out1[channel] = encodeLinear(w1[channel][0]*vb + w1[channel][1]*vc + w1[channel][2]*va)
			out2[channel] = encodeLinear(w2[channel][1]*vc + w2[channel][2]*va)
		}
	}
}

// encodeLinear converts linear light to an encoded byte. It clamps the value to
// the range 0 to 1.
func encodeLinear(value float32) uint8 {
	// A negative value has a negative bit pattern as int32. Values below
	// 2^-20 clamp to the first entry, values of 1 and more to the last.
	index := int32(math.Float32bits(value))>>encodeShift - encodeIndexBase
	index = min(max(index, 0), encodeEntries)

	return encodedBytes[index]
}

// linearizeSignal converts a decoder output to linear light. It clamps the value
// to the range 0 to 1.
func linearizeSignal(value float32) float32 {
	index := int32(value*linearizeSteps + 0.5)
	index = min(max(index, 0), linearizeSteps)

	return linearSignal[index]
}

// meanScanWeight returns the mean light of the output rows of a flat picture, for
// a line with the weight 1.
func meanScanWeight() float32 {
	var sum float32
	for _, weights := range scanWeights {
		for _, weight := range weights {
			sum += weight
		}
	}

	return sum / Scale
}

// kernelWeights returns the Gaussian weights of the source taps for each output
// position inside one source pixel or line.
func kernelWeights(hardness float64, normalize bool) (weights [Scale][kernelTaps]float32) {
	for position := range Scale {
		offset := (float64(position)+0.5)/Scale - 0.5

		var sum float64
		var raw [kernelTaps]float64
		for tap := range kernelTaps {
			distance := float64(tap-1) - offset
			raw[tap] = math.Exp2(hardness * distance * distance)
			sum += raw[tap]
		}

		for tap := range kernelTaps {
			if normalize {
				raw[tap] /= sum
			}

			weights[position][tap] = float32(raw[tap])
		}
	}

	return weights
}

// srgbToLinear converts an encoded sRGB value to linear light.
func srgbToLinear(value float64) float64 {
	if value <= srgbLinearLimit {
		return value / srgbSlope
	}

	return math.Pow((value+srgbOffset)/(1+srgbOffset), srgbGamma)
}

// linearToSRGB converts linear light to an encoded sRGB value.
func linearToSRGB(value float64) float64 {
	if value < srgbEncodedLimit {
		return value * srgbSlope
	}

	return (1+srgbOffset)*math.Pow(value, 1/srgbGamma) - srgbOffset
}
