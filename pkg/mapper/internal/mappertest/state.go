package mappertest

import (
	"bytes"
	"testing"

	"github.com/retroenv/nesgoemu/internal/stateio"
	"github.com/retroenv/retrogolib/assert"
)

// RejectsState checks that a mapper does not load a snapshot of its current
// state. Use it after a test sets a register to an invalid value.
func RejectsState(t *testing.T, mapper stateio.Device) {
	t.Helper()

	var data bytes.Buffer
	assert.NoError(t, mapper.TransferState(stateio.NewWriter(&data)))
	assert.ErrorContains(t, mapper.TransferState(stateio.NewReader(&data)), "invalid")
}
