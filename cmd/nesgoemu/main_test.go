package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/retroenv/nesgoemu/pkg/display"
	"github.com/retroenv/retrogolib/arch/system/nes/cartridge"
	"github.com/retroenv/retrogolib/assert"
	"github.com/retroenv/retrogolib/cli"
)

func TestReadCartridge(t *testing.T) {
	path := filepath.Join(t.TempDir(), "game.nes")
	_, err := readCartridge(path)
	assert.ErrorIs(t, err, os.ErrNotExist)
	assert.NoError(t, os.WriteFile(path, []byte("invalid"), 0o644))
	_, err = readCartridge(path)
	assert.ErrorContains(t, err, "reading cartridge")

	want := cartridge.New()
	want.PRG[0] = 0x42
	file, err := os.Create(path)
	assert.NoError(t, err)
	assert.NoError(t, want.Save(file))
	assert.NoError(t, file.Close())
	got, err := readCartridge(path)
	assert.NoError(t, err)
	assert.Equal(t, want.PRG, got.PRG)
	assert.Equal(t, want.CHR, got.CHR)
	assert.Equal(t, want.Mapper, got.Mapper)
}

func TestEmulatorFlags(t *testing.T) {
	var options optionFlags
	var positional positionalArguments
	flags := cli.NewFlagSet("nesgoemu")
	flags.AddSection("Options", &options)
	flags.AddPositional(&positional)
	_, err := flags.Parse([]string{"-features", "-no-summary", "-palette", "colors.pal", "game.nes"})
	assert.NoError(t, err)
	assert.True(t, options.Features)
	assert.True(t, options.NoSummary)
	assert.Equal(t, "colors.pal", options.Palette)
	assert.Equal(t, "game.nes", positional.File)
	assert.Equal(t, -1, options.Entrypoint)
	assert.Equal(t, "crt", options.Filter)
	assert.True(t, options.Blend)

	_, err = flags.Parse([]string{"-blend=false", "game.nes"})
	assert.NoError(t, err)
	assert.False(t, options.Blend)
}

// TestDisplayOptionsBlendNeedsFilter checks that frame blending, which is on by
// default, applies only with a display filter, so -filter none does not fail.
func TestDisplayOptionsBlendNeedsFilter(t *testing.T) {
	tests := []struct {
		blend  bool
		count  int
		filter string
	}{
		{blend: true, count: 2, filter: "crt"},
		{blend: false, count: 1, filter: "crt"},
		{blend: true, count: 1, filter: "none"},
	}

	for _, tt := range tests {
		opts, err := displayOptions(optionFlags{
			Blend:  tt.blend,
			Filter: tt.filter,
		})
		assert.NoError(t, err)
		assert.Len(t, opts, tt.count)
	}
}

func TestEmulatorOptionsRejectsMissingPalette(t *testing.T) {
	_, err := emulatorOptions(optionFlags{
		Palette: filepath.Join(t.TempDir(), "missing.pal"),
	}, cartridge.New(), "game.nes")
	assert.ErrorIs(t, err, os.ErrNotExist)
}

func TestEmulatorOptionsRejectsUnknownFilter(t *testing.T) {
	_, err := emulatorOptions(optionFlags{
		Filter: "royale",
	}, cartridge.New(), "game.nes")
	assert.ErrorIs(t, err, display.ErrUnknownMode)
}

func TestEmulatorOptionsAcceptsFilter(t *testing.T) {
	_, err := emulatorOptions(optionFlags{
		Filter: "composite",
	}, cartridge.New(), "game.nes")
	assert.NoError(t, err)
}

func TestEmulateFileRejectsInvalidMapper128Layout(t *testing.T) {
	path := filepath.Join(t.TempDir(), "game.nes")
	cart := cartridge.New()
	cart.Mapper = 128
	cart.NES2 = &cartridge.NES2Metadata{
		Submapper: 1,
	}

	file, err := os.Create(path)
	assert.NoError(t, err)
	assert.NoError(t, cart.Save(file))
	assert.NoError(t, file.Close())

	err = emulateFile(t.Context(), optionFlags{}, path)
	assert.ErrorContains(t, err, "submapper 0 layout")
}

func TestROMMediaOpensRequestedPath(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "video")
	assert.NoError(t, os.MkdirAll(filepath.Join(dir, "streams"), 0o755))
	assert.NoError(t, os.WriteFile(filepath.Join(dir, "frames.dat"), []byte("sidecar"), 0o644))
	assert.NoError(t, os.WriteFile(filepath.Join(dir, "streams", "frames.dat"), []byte("nested"), 0o644))

	media := romMedia{
		dir: dir,
	}
	defer media.close()

	for _, test := range []struct {
		request string
		want    string
	}{
		{request: "streams/frames.dat", want: "nested"},
		{request: "video/frames.dat", want: "sidecar"},
	} {
		reader, err := media.open(test.request)
		assert.NoError(t, err)
		got := make([]byte, len(test.want))
		_, err = io.ReadFull(io.NewSectionReader(reader, 0, int64(len(got))), got)
		assert.NoError(t, err)
		assert.Equal(t, test.want, string(got))
	}

	_, err := media.open("missing/frames.dat")
	assert.ErrorIs(t, err, os.ErrNotExist)
	_, err = media.open("../frames.dat")
	assert.ErrorContains(t, err, "invalid media path")
}
