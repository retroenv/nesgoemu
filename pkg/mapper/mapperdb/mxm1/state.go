package mxm1

import (
	"errors"
	"fmt"
	"math"

	"github.com/retroenv/nesgoemu/internal/stateio"
)

// maxWindowOffset is the offset of the last bank that a bank register can select
// in the largest window.
const maxWindowOffset = math.MaxUint16 * prgBankSize

// SnapshotFormat identifies the direct mapper state format. The state of mapper
// 801 also has the line timer.
func (m *Mapper) SnapshotFormat() string {
	return m.snapshotFormat
}

// TransferState keeps effective windows separate from register readback.
func (m *Mapper) TransferState(archive *stateio.Archive) error {
	if err := m.Base.TransferState(archive); err != nil {
		return fmt.Errorf("transferring MXM-1 base: %w", err)
	}
	if err := m.transferRegisters(archive); err != nil {
		return err
	}
	if err := archive.Values(&m.fetch.dummyAttribute); err != nil {
		return fmt.Errorf("transferring MXM-1 latch: %w", err)
	}
	if m.isMapper801 {
		if err := archive.Values(&m.lines.elapsed, &m.lines.held, &m.lines.blank, &m.lines.lineCounted); err != nil {
			return fmt.Errorf("transferring mapper 801 line timer: %w", err)
		}
	}

	if archive.Reading() && !m.validState() {
		return errors.New("invalid MXM-1 snapshot registers")
	}

	for _, windows := range [][]window{m.cpuWindows[:], m.ppuWindows[:], m.ntWindows[:]} {
		for i := range windows {
			if err := m.transferWindow(archive, &windows[i]); err != nil {
				return err
			}
		}
	}

	return nil
}

// validState reports whether the restored selectors are in the range of their
// registers. The selectors are indexes of fixed tables.
func (m *Mapper) validState() bool {
	return m.prgSelect <= prgSelectMask && m.chrSelect <= m.chrSelectMask && m.swizzlePage <= m.swizzlePageMask &&
		m.descriptor.selected <= ntSelectMask && m.nametable.selected <= ntSelectMask &&
		m.lines.valid() && m.fetch.tileTable <= ntSelectMask && m.fetch.metatileFetchesLeft <= postNameFetchCount
}

func (m *Mapper) transferWindow(archive *stateio.Archive, w *window) error {
	source := 0
	// The index is part of the snapshot format. The last entry is the RAM of a
	// mapper 801 CPU window, which excludes the nametable page.
	memories := [][]byte{nil, m.prgROM, m.chrROM, m.ram, m.ram[:len(m.ram)-ntBankSize]}

	if !archive.Reading() && len(w.data) > 0 {
		source = -1
		for i, data := range memories {
			if len(data) == len(w.data) && len(data) > 0 && &data[0] == &w.data[0] {
				source = i
				break
			}
		}

		if source < 0 {
			return errors.New("unknown MXM-1 snapshot window backing")
		}
	}

	if err := archive.Values(&source, &w.offset, &w.writable, &w.prg); err != nil {
		return fmt.Errorf("transferring MXM-1 window: %w", err)
	}
	if !archive.Reading() {
		return nil
	}

	if source < 0 || source >= len(memories) || w.offset < 0 || w.offset > maxWindowOffset {
		return errors.New("invalid MXM-1 snapshot window")
	}
	w.data = memories[source]

	return nil
}

// transferRegisters keeps the field order of the snapshot format.
func (m *Mapper) transferRegisters(archive *stateio.Archive) error {
	if err := archive.Values(
		&m.prgMode, &m.prgSelect, &m.prgFlags, &m.prgBanks, &m.readLatch, &m.altEnabled,
		&m.altRAM, &m.altBank, &m.chrMode, &m.chrSelect, &m.chrRAM, &m.chrBanks,
		&m.irqEnabled, &m.irqTarget, &m.irqData, &m.scanline, &m.irqPending, &m.previousPending,
		&m.picc, &m.peckCycles, &m.descriptor.enabled, &m.attributeMode, &m.descriptor.selected, &m.descriptorRAM,
		&m.patternRAM, &m.descriptor.banks, &m.manualScroll, &m.verticalPosition, &m.nametable.enabled, &m.ntMode,
		&m.nametable.selected, &m.ntRAM, &m.nametable.banks,
		&m.wideBanks, &m.spriteMode, &m.secondSet, &m.spriteSecondSet, &m.writeBank, &m.copySource,
		&m.copyDestination, &m.copyFrom, &m.copyTo, &m.metatileEnabled, &m.metatileTables, &m.metatileStride,
		&m.metatileFrame, &m.swizzleEnabled, &m.swizzleTable, &m.swizzleCursor, &m.swizzlePage, &m.stateCursor,
		&m.swizzleNTFlip801, &m.swizzleOffset801, &m.swizzlePosition801,
		&m.ppuRegisters, &m.scrollDirty, &m.fetch.lastAddress, &m.fetch.repeatCount, &m.fetch.frameStart, &m.fetch.inFrame,
		&m.fetch.nameReads, &m.fetch.previousNameReads, &m.fetch.metatileFetchesLeft, &m.fetch.metatileLow, &m.fetch.metatileHigh, &m.fetch.metatilePalette,
		&m.fetch.descriptorFetchesLeft, &m.fetch.tileOffset, &m.fetch.tileTable, &m.fetch.tileFineY,
	); err != nil {
		return fmt.Errorf("transferring MXM-1 registers: %w", err)
	}

	return nil
}
