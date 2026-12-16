package ppu

import (
	"testing"

	"github.com/retroenv/nesgoemu/pkg/ppu/control"
	"github.com/retroenv/nesgoemu/pkg/ppu/mask"
	"github.com/retroenv/retrogolib/assert"
)

const showAll = mask.MASK_BG | mask.MASK_SPR | mask.MASK_BG_CLIP | mask.MASK_SPR_CLIP

// newTestPicture returns a picture in which each palette entry holds its index.
// Tile 1 has color 1 in all pixels. Tile 2 has color 2 in its left column.
// Tile 1 of the second pattern table has color 3 in all pixels.
func newTestPicture() *Picture {
	picture := &Picture{Mask: showAll}
	for index := range picture.Palette {
		picture.Palette[index] = byte(index)
	}
	for index := range picture.OAM {
		picture.OAM[index] = 0xFF
	}

	for row := range 8 {
		picture.PatternTables[0x0010+row] = 0xFF
		picture.PatternTables[0x0028+row] = 0x80
		picture.PatternTables[0x1010+row] = 0xFF
		picture.PatternTables[0x1018+row] = 0xFF
	}

	return picture
}

func TestPictureRender(t *testing.T) {
	picture := newTestPicture()
	picture.ScrollX = 8
	picture.NameTables[0][1] = 1
	picture.NameTables[0][2] = 1
	picture.NameTables[0][0x3C0] = 2 << 2 // Palette 2 for the tiles 2 and 3.
	picture.NameTables[1][0] = 1
	// A sprite shows one line below its Y value. The first sprite is in front of
	// the background and the second sprite is behind it.
	copy(picture.OAM[:], []byte{
		0, 2, 0x01, 0,
		0, 2, 0x20, 8,
		99, 2, 0x20, 100,
	})

	capture := picture.Render()

	assert.False(t, capture.Partial)
	assert.Equal(t, Width*Height, capture.Rendered())
	for _, tt := range []struct {
		name  string
		x     int
		y     int
		index byte
	}{
		{"background with scroll", 0, 0, 1},
		{"attribute area", 8, 0, 9},
		{"sprite in front", 0, 1, 0x16},
		{"sprite behind", 8, 1, 9},
		{"sprite behind the backdrop color", 100, 100, 0x12},
		{"backdrop", 120, 100, 0},
		{"next nametable", 248, 0, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.index, capture.Indices[tt.y*Width+tt.x])
		})
	}
}

func TestPictureRegisters(t *testing.T) {
	for _, tt := range []struct {
		name     string
		change   func(picture *Picture)
		index    byte
		emphasis byte
	}{
		{
			name:   "NMI enabled without a CPU",
			change: func(picture *Picture) { picture.Control = control.CTRL_NMI },
			index:  1,
		},
		{
			name:   "second pattern table",
			change: func(picture *Picture) { picture.Control = control.CTRL_BG_1000 },
			index:  3,
		},
		{
			name:   "nametable selection",
			change: func(picture *Picture) { picture.Control = 3 },
			index:  0,
		},
		{
			name:   "vertical scroll",
			change: func(picture *Picture) { picture.ScrollY = 8 },
			index:  0,
		},
		{
			name:   "left column hidden",
			change: func(picture *Picture) { picture.Mask &^= mask.MASK_BG_CLIP },
			index:  0,
		},
		{
			name:   "rendering off",
			change: func(picture *Picture) { picture.Mask = 0 },
			index:  0,
		},
		{
			name:     "emphasis bit 7",
			change:   func(picture *Picture) { picture.Mask |= 0x80 },
			index:    1,
			emphasis: 4,
		},
		{
			name:   "palette mirror ignored",
			change: func(picture *Picture) { picture.Mask = 0; picture.Palette[0x10] = 0x2A },
			index:  0,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			picture := newTestPicture()
			picture.NameTables[0][0] = 1
			tt.change(picture)

			capture := picture.Render()
			assert.Equal(t, tt.index, capture.Indices[0])
			assert.Equal(t, tt.emphasis, capture.Emphasis[0])
		})
	}
}
