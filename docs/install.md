# Install

## Install nesgoemu

Install nesgoemu with Go 1.25 or later:

```bash
go install github.com/retroenv/nesgoemu/cmd/nesgoemu@latest
```

## Install SDL

The window and the sound need the SDL3 or SDL2 library. nesgoemu tries SDL3
first, and uses SDL2 if SDL3 does not start. Console mode (`-c`) does not need
SDL.

| System | Command |
| --- | --- |
| macOS (Homebrew) | `brew install sdl3` |
| Debian 13, Ubuntu 25.04 and later | `sudo apt install libsdl3-0` |
| Older Debian and Ubuntu | `sudo apt install libsdl2-2.0-0` |
| Fedora | `sudo dnf install SDL3` |

On Windows, download SDL3 from the
[SDL releases](https://github.com/libsdl-org/SDL/releases). Put `SDL3.dll` in
the folder of `nesgoemu.exe`.

On other systems, install the SDL3 or SDL2 package of the package manager.

## Troubleshooting

If the window does not open, do these checks:

1. Make sure that SDL3 or SDL2 is installed.
2. On Linux, nesgoemu loads `libSDL3.so.0` or `libSDL2-2.0.so.0`. Make sure that
   the library is in the library path.
3. On macOS, nesgoemu loads `libSDL3.dylib` or `libSDL2.dylib`. If Homebrew
   installed SDL in `/opt/homebrew/lib`, start nesgoemu with
   `DYLD_FALLBACK_LIBRARY_PATH=/opt/homebrew/lib`.
4. On Windows, make sure that `SDL3.dll` or `SDL2.dll` is in the folder of
   `nesgoemu.exe` or in a folder of `PATH`.

If there is no audio device, use `-m` to mute the sound.

See also: [usage.md](usage.md).
