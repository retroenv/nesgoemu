package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
	saveCartridge(t, path, want)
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

	saveCartridge(t, path, cart)

	err := emulateFile(t.Context(), optionFlags{}, path)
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

func TestEmulateFileRejectsLargeAddress(t *testing.T) {
	path := filepath.Join(t.TempDir(), "game.nes")
	saveCartridge(t, path, cartridge.New())

	const large = 0x1c000
	for _, wav := range []string{"", filepath.Join(t.TempDir(), "audio.wav")} {
		err := emulateFile(t.Context(), optionFlags{
			Entrypoint: large,
			NoGui:      true,
			StopAt:     0x8000,
			WAV:        wav,
		}, path)
		assert.ErrorContains(t, err, "option -e: address 0x1c000")

		err = emulateFile(t.Context(), optionFlags{
			Entrypoint: 0x8000,
			NoGui:      true,
			StopAt:     large,
			WAV:        wav,
		}, path)
		assert.ErrorContains(t, err, "option -s: address 0x1c000")
	}
}

// TestFailedRecordingAllowsRetry checks that a failed recording removes its
// incomplete file. The file blocked the next recording before.
func TestFailedRecordingAllowsRetry(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "game.nes")
	saveCartridge(t, path, cartridge.New())
	options := optionFlags{
		AudioFrames: math.MaxUint32,
		Entrypoint:  0x8000,
		StopAt:      -1,
		WAV:         filepath.Join(dir, "audio.wav"),
	}

	assert.ErrorContains(t, emulateFile(t.Context(), options, path), "exceeds the WAV size limit")
	_, err := os.Stat(options.WAV)
	assert.ErrorIs(t, err, os.ErrNotExist)

	options.AudioFrames = 10
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	assert.ErrorIs(t, emulateFile(ctx, options, path), context.Canceled)
	_, err = os.Stat(options.WAV)
	assert.ErrorIs(t, err, os.ErrNotExist)

	assert.NoError(t, emulateFile(t.Context(), options, path))
	info, err := os.Stat(options.WAV)
	assert.NoError(t, err)
	assert.Equal(t, int64(44+2*10), info.Size())
}

// TestRecordingKeepsExistingFile checks that a recording does not change or
// remove a file that it did not create.
func TestRecordingKeepsExistingFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "game.nes")
	saveCartridge(t, path, cartridge.New())
	wav := filepath.Join(dir, "audio.wav")
	assert.NoError(t, os.WriteFile(wav, []byte("keep"), 0o600))

	err := emulateFile(t.Context(), optionFlags{
		AudioFrames: 10,
		Entrypoint:  0x8000,
		StopAt:      -1,
		WAV:         wav,
	}, path)
	assert.ErrorIs(t, err, os.ErrExist)

	data, err := os.ReadFile(wav)
	assert.NoError(t, err)
	assert.Equal(t, "keep", string(data))
}

func saveCartridge(t *testing.T, path string, cart *cartridge.Cartridge) {
	t.Helper()

	file, err := os.Create(path)
	assert.NoError(t, err)
	assert.NoError(t, cart.Save(file))
	assert.NoError(t, file.Close())
}

// TestMainPrintsErrorsToStderr runs the program in a child process, because
// main ends the process.
func TestMainPrintsErrorsToStderr(t *testing.T) {
	const childVariable = "NESGOEMU_TEST_MAIN"
	if os.Getenv(childVariable) != "" {
		os.Args = []string{"nesgoemu", "missing.nes"}
		main()
		return
	}

	command := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestMainPrintsErrorsToStderr$")
	command.Env = append(os.Environ(), childVariable+"=1")
	var stderr, stdout bytes.Buffer
	command.Stderr = &stderr
	command.Stdout = &stdout

	exit, ok := errors.AsType[*exec.ExitError](command.Run())
	assert.True(t, ok)
	assert.Equal(t, 1, exit.ExitCode())
	assert.Contains(t, stderr.String(), "emulation failed: ")
	assert.False(t, strings.Contains(stdout.String(), "emulation failed"))
}
