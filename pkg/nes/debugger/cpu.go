package debugger

import (
	"encoding/json"
	"net/http"
)

func (d *Debugger) cpuState(w http.ResponseWriter, _ *http.Request) {
	state := d.bus.CPU.State()

	res := cpuState{
		A:      hexByte(state.A),
		X:      hexByte(state.X),
		Y:      hexByte(state.Y),
		PC:     hexWord(state.PC),
		SP:     hexByte(state.SP),
		Cycles: hexQword(state.Cycles),
		Flags: cpuFlags{
			C: hexByte(state.Flags.C),
			Z: hexByte(state.Flags.Z),
			I: hexByte(state.Flags.I),
			D: hexByte(state.Flags.D),
			B: hexByte(state.Flags.B),
			V: hexByte(state.Flags.V),
			N: hexByte(state.Flags.N),
		},
		Interrupts: cpuInterrupts{
			NMI: cpuInterruptState{
				Running:   state.Interrupts.NMIRunning,
				Triggered: state.Interrupts.NMITriggered,
			},
			IRQ: cpuInterruptState{
				Running:   state.Interrupts.IrqRunning,
				Triggered: state.Interrupts.IrqTriggered,
			},
		},
	}

	_ = json.NewEncoder(w).Encode(res)
}

func (d *Debugger) cpuPause(_ http.ResponseWriter, _ *http.Request) {
	// TODO implement
}

type cpuFlags struct {
	B hexByte `json:"b"`
	C hexByte `json:"c"`
	D hexByte `json:"d"`
	I hexByte `json:"i"`
	N hexByte `json:"n"`
	V hexByte `json:"v"`
	Z hexByte `json:"z"`
}

type cpuState struct {
	A          hexByte       `json:"a"`
	Cycles     hexQword      `json:"cycles"`
	Flags      cpuFlags      `json:"flags"`
	Interrupts cpuInterrupts `json:"interrupts"`
	PC         hexWord       `json:"pc"`
	SP         hexByte       `json:"sp"`
	X          hexByte       `json:"x"`
	Y          hexByte       `json:"y"`
}

type cpuInterrupts struct {
	IRQ cpuInterruptState `json:"irq"`
	NMI cpuInterruptState `json:"nmi"`
}

type cpuInterruptState struct {
	Running   bool `json:"running"`
	Triggered bool `json:"triggered"`
}
