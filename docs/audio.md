# Audio

The APU contains two pulse channels, a triangle channel, a noise channel, a
delta modulation channel (DMC), and the frame counter. Each unit has its own
package under `pkg/apu`. The parent package decodes the registers, clocks the
units, aggregates the interrupts, and mixes the channel levels.

`pkg/nes` steps the APU once per CPU cycle. The pulse, noise, and DMC timers
advance once per APU cycle, which is every second CPU cycle. The triangle timer
advances on every CPU cycle.

The mixed signal goes to the sampler, which converts it to mono 16-bit samples
at 44100 Hz. The output stage then applies the filter chain of the NES and holds
the samples for playback. `pkg/nes` implements the `audio.Backend` interface of
retrogolib and fills the playback buffer. A full sample queue drops its oldest
samples to keep latency bounded. An empty queue writes silence.

Audio output uses the SDL3 audio renderer from retrogolib. If SDL3 does not
start, it uses the SDL2 audio renderer. It is active in GUI mode only. The `-m`
flag disables it.

The implementation follows these NESdev wiki pages:

| Topic | Page |
| --- | --- |
| APU overview, register map, status register | https://www.nesdev.org/wiki/APU |
| Pulse channels | https://www.nesdev.org/wiki/APU_Pulse |
| Triangle channel | https://www.nesdev.org/wiki/APU_Triangle |
| Noise channel | https://www.nesdev.org/wiki/APU_Noise |
| DMC channel | https://www.nesdev.org/wiki/APU_DMC |
| Envelope, sweep, and length counter units | https://www.nesdev.org/wiki/APU_Envelope, https://www.nesdev.org/wiki/APU_Sweep, https://www.nesdev.org/wiki/APU_Length_Counter |
| Frame counter and frame interrupt | https://www.nesdev.org/wiki/APU_Frame_Counter |
| Mixer and output filters | https://www.nesdev.org/wiki/APU_Mixer |
| Power-up register values | https://www.nesdev.org/wiki/CPU_power_up_state#APU |
| NTSC clock rates | https://www.nesdev.org/wiki/Cycle_reference_chart |

The CPU makes each register access on its bus cycle. The Rainbow mapper adds
its expansion audio level to the APU output.
