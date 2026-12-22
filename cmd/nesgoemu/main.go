// Package main implements a NES ROM emulator.
//
// The blank imports register the SDL renderers with retrogolib. GUI and audio use
// SDL3 first and use SDL2 if SDL3 does not start.
package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"

	"github.com/retroenv/nesgoemu/internal/mcpserver"
	"github.com/retroenv/nesgoemu/pkg/display"
	"github.com/retroenv/nesgoemu/pkg/nes"
	"github.com/retroenv/nesgoemu/pkg/ppu"
	"github.com/retroenv/retrogolib/app"
	"github.com/retroenv/retrogolib/app/buildinfo"
	"github.com/retroenv/retrogolib/arch/system/nes/cartridge"
	"github.com/retroenv/retrogolib/cli"
	_ "github.com/retroenv/retrogolib/host/audio/sdl2"
	_ "github.com/retroenv/retrogolib/host/audio/sdl3"
	_ "github.com/retroenv/retrogolib/host/gui/sdl2"
	_ "github.com/retroenv/retrogolib/host/gui/sdl3"
)

// optionFlags holds the command-line options of the emulator.
// The field order sets the order of the usage output.
type optionFlags struct {
	Filter  string `flag:"filter" usage:"display filter: none, crt, svideo or composite" default:"crt"`
	Blend   bool   `flag:"blend" usage:"blend each frame with the frame before it to remove flicker, use -blend=false to turn off (default: true)" default:"true"`
	NoGui   bool   `flag:"c" usage:"console mode, disable GUI"`
	Palette string `flag:"palette" usage:"RGB .pal file (192 or 1536 bytes)"`

	AudioFrames uint64 `flag:"audio-frames" usage:"number of sample frames to record with -wav" default:"441000"`
	NoAudio     bool   `flag:"m" usage:"mute audio output"`
	WAV         string `flag:"wav" usage:"write deterministic audio to a new WAV file"`

	Entrypoint int  `flag:"e" usage:"entrypoint to start the CPU" default:"-1"`
	StopAt     int  `flag:"s" usage:"stop execution at address" default:"-1"`
	Tracing    bool `flag:"t" usage:"print CPU tracing"`

	Debug        bool   `flag:"d" usage:"start built-in webserver for debug mode"`
	DebugAddress string `flag:"a" usage:"listening address for the debug server to use" default:"127.0.0.1:8080"`

	Features  bool `flag:"features" usage:"print the hardware features that the program used when the emulator stops"`
	NoPrintf  bool `flag:"no-printf" usage:"ignore program text output written to $401B and $401C"`
	NoSummary bool `flag:"no-summary" usage:"do not print the run summary when the emulator stops"`
}

// positionalArguments holds the positional command-line arguments.
type positionalArguments struct {
	File string `arg:"positional" required:"true" usage:"file to emulate"`
}

var (
	version = "dev"
	commit  = ""
	date    = ""
)

func main() {
	ctx := app.Context()
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		if err := mcpserver.Main(ctx, os.Args[2:], buildinfo.Version(version, commit, date)); err != nil {
			fmt.Fprintf(os.Stderr, "mcp server failed: %v\n", err)
			os.Exit(1)
		}

		return
	}

	options, input := readArguments()

	if err := emulateFile(ctx, options, input); err != nil {
		fmt.Fprintf(os.Stderr, "emulation failed: %v\n", err)
		os.Exit(1)
	}
}

func readArguments() (optionFlags, string) {
	options := optionFlags{}
	positional := positionalArguments{}

	flagSet := cli.NewFlagSet("nesgoemu")
	flagSet.AddSection("Options", &options)
	flagSet.AddPositional(&positional)

	// The flag set prints the usage text by itself for -h and for invalid flags.
	if _, err := flagSet.Parse(os.Args[1:]); err != nil {
		if errors.Is(err, cli.ErrHelpRequested) {
			os.Exit(0)
		}

		var missing *cli.MissingArgsError
		if errors.As(err, &missing) {
			printBanner()
			flagSet.ShowUsage()
		}

		os.Exit(1)
	}

	return options, positional.File
}

func printBanner() {
	fmt.Println("[-----------------------------]")
	fmt.Println("[ nesgoemu - NES ROM emulator ]")
	fmt.Printf("[-----------------------------]\n\n")
	fmt.Printf("version: %s\n\n", buildinfo.Version(version, commit, date))
}

func emulateFile(ctx context.Context, options optionFlags, input string) error {
	if err := validateAddresses(options); err != nil {
		return err
	}

	cart, err := readCartridge(input)
	if err != nil {
		return err
	}

	media := romMedia{
		dir: filepath.Dir(input),
	}
	defer media.close()
	mediaOption := nes.WithCartridgeMediaOpener(media.open)

	if options.WAV != "" {
		return recordWAV(ctx, cart, mediaOption, options)
	}

	opts, err := emulatorOptions(options, cart, input)
	if err != nil {
		return err
	}

	if err := nes.Start(ctx, append(opts, mediaOption)...); err != nil {
		return fmt.Errorf("starting emulator: %w", err)
	}

	return nil
}

// validateAddresses rejects addresses above the CPU address space. A negative
// value means that the option is not set.
func validateAddresses(options optionFlags) error {
	if options.Entrypoint > math.MaxUint16 {
		return fmt.Errorf("option -e: address 0x%x is above 0xffff", options.Entrypoint)
	}
	if options.StopAt > math.MaxUint16 {
		return fmt.Errorf("option -s: address 0x%x is above 0xffff", options.StopAt)
	}

	return nil
}

func emulatorOptions(options optionFlags, cart *cartridge.Cartridge, input string) ([]nes.Option, error) {
	opts := []nes.Option{
		nes.WithCartridge(cart),
		nes.WithSavePath(input + ".sav"),
	}

	if !options.NoSummary {
		opts = append(opts, nes.WithSummaryTarget(os.Stdout))
	}

	if options.Features {
		opts = append(opts, nes.WithSummaryFeatures())
	}

	displayOpts, err := displayOptions(options)
	if err != nil {
		return nil, err
	}
	opts = append(opts, displayOpts...)

	if options.Debug {
		opts = append(opts, nes.WithDebug(options.DebugAddress))
	}

	if options.Tracing {
		opts = append(opts, nes.WithTracing())
	}

	if options.Entrypoint >= 0 {
		opts = append(opts, nes.WithEntrypoint(options.Entrypoint))
	}

	if options.StopAt >= 0 {
		opts = append(opts, nes.WithStopAt(options.StopAt))
	}

	if options.NoGui {
		opts = append(opts, nes.WithDisabledGUI())
	}

	if options.NoAudio {
		opts = append(opts, nes.WithDisabledAudio())
	}

	if options.NoPrintf {
		opts = append(opts, nes.WithDisabledPrintf())
	}

	return opts, nil
}

// displayOptions returns the emulator options of the display palette and filter.
func displayOptions(options optionFlags) ([]nes.Option, error) {
	var opts []nes.Option
	if options.Palette != "" {
		palette, err := readDisplayPalette(options.Palette)
		if err != nil {
			return nil, err
		}
		opts = append(opts, nes.WithDisplayPalette(palette))
	}

	filter := display.ModeNone
	if options.Filter != "" {
		var err error
		filter, err = display.ParseMode(options.Filter)
		if err != nil {
			return nil, fmt.Errorf("parsing display filter: %w", err)
		}
		opts = append(opts, nes.WithDisplayFilter(filter))
	}

	// Frame blending needs a filter. Without a filter, the GUI shows the PPU
	// picture, so the default blending does not apply.
	if options.Blend && filter != display.ModeNone {
		opts = append(opts, nes.WithFrameBlending())
	}

	return opts, nil
}

func readCartridge(path string) (*cartridge.Cartridge, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("opening file %q: %w", path, err)
	}
	defer func() { _ = file.Close() }()

	cart, err := cartridge.LoadFile(file)
	if err != nil {
		return nil, fmt.Errorf("reading cartridge: %w", err)
	}
	return cart, nil
}

// recordWAV records to a new file. It removes the file when the recording fails.
func recordWAV(ctx context.Context, cart *cartridge.Cartridge, mediaOption nes.Option, options optionFlags) error {
	sys, err := nes.NewSystem(nes.NewOptions(nes.WithCartridge(cart), mediaOption, nes.WithSavePath("")))
	if err != nil {
		return fmt.Errorf("creating recording system: %w", err)
	}
	if options.Entrypoint >= 0 {
		sys.PC = uint16(options.Entrypoint)
	}

	file, err := os.OpenFile(options.WAV, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return fmt.Errorf("creating WAV file: %w", err)
	}

	err = sys.WriteWAV(ctx, file, options.AudioFrames)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}

	if err == nil {
		return nil
	}

	err = fmt.Errorf("recording WAV file: %w", err)
	if removeErr := os.Remove(options.WAV); removeErr != nil {
		return errors.Join(err, fmt.Errorf("removing incomplete WAV file: %w", removeErr))
	}

	return err
}

// readDisplayPalette reads and parses an RGB .pal file.
func readDisplayPalette(path string) (ppu.DisplayPalette, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return ppu.DisplayPalette{}, fmt.Errorf("reading display palette: %w", err)
	}

	palette, err := ppu.ParseDisplayPalette(data)
	if err != nil {
		return ppu.DisplayPalette{}, fmt.Errorf("display palette: %w", err)
	}
	return palette, nil
}
