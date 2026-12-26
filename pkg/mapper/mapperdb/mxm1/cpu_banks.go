package mxm1

func (m *Mapper) cpuReadWindow(slot int) window {
	if m.isMapper801 || slot != alternateSlot || !m.altEnabled {
		return m.cpuWindows[slot]
	}

	data := m.prgROM
	if m.altRAM {
		data = m.ram
	}

	return window{
		data:   data,
		offset: int(m.altBank) * prgBankSize,
		prg:    !m.altRAM,
	}
}

func (m *Mapper) mapCPU(slot int, bank uint16, flags byte) {
	if m.isMapper801 {
		// Only nine bits of the PRG bank register select an address.
		bank &= prgBankMask801
	}

	w := window{
		data: m.prgROM,
		prg:  true,
	}

	if flags&bankSourceRAM != 0 {
		w.data = m.ram
		if m.isMapper801 {
			w.data = w.data[:len(w.data)-ntBankSize]
		}

		w.writable = true
		w.prg = false
	}

	if flags&prgGraphicsLatch != 0 {
		// Graphics-aperture banks use unsigned offsets without wrap. A bank
		// after the end of the memory does not change the current mapping.
		if flags&bankSourceRAM == 0 {
			w.data = m.chrROM
			w.prg = false
		}

		w.offset = int(bank) * prgBankSize
		if w.offset+prgBankSize > len(w.data) {
			return
		}
	} else if len(w.data)/prgBankSize > 0 {
		// A bank value of $8000 or more is a negative 16-bit number. The bank
		// is that number as an unsigned 32-bit value, modulo the bank count.
		// With a power-of-two bank count, bank $FFFF selects the last bank.
		w.offset = int(uint32(int32(int16(bank)))%uint32(len(w.data)/prgBankSize)) * prgBankSize
	}

	m.cpuWindows[slot] = w
}

func (m *Mapper) mapSelectedCPU() {
	slot := int(m.prgSelect)
	if slot == alternateSlot && m.altEnabled {
		// Keep the normal-bank writes for later. Do not replace the active
		// alternate interrupt-side mapping.
		return
	}

	m.mapCPU(slot, m.prgBanks[slot], m.prgFlags[slot])
}

func (m *Mapper) mapAlternateCPU() {
	if m.altEnabled {
		var flags byte
		if m.altRAM {
			flags = bankSourceRAM
		}

		m.mapCPU(alternateSlot, m.altBank, flags)
	} else {
		m.mapCPU(alternateSlot, m.prgBanks[alternateSlot], m.prgFlags[alternateSlot])
	}
}
