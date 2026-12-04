//go:build test

package interactor

import (
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func u32le(v uint32) []byte {
	return binary.LittleEndian.AppendUint32(nil, v)
}

func concat(parts ...[]byte) []byte {
	var out []byte
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func TestDecodeTransactionError(t *testing.T) {
	tests := []struct {
		name string
		data []byte
		want string
	}{
		{"unit variant", u32le(0), `"AccountInUse"`},
		{"last unit variant", u32le(38), `"CommitCancelled"`},
		{"instruction error custom", concat(u32le(8), []byte{2}, u32le(25), u32le(6002)), `{"InstructionError":[2,{"Custom":6002}]}`},
		{"instruction error unit", concat(u32le(8), []byte{1}, u32le(5)), `{"InstructionError":[1,"InsufficientFunds"]}`},
		{"duplicate instruction", concat(u32le(30), []byte{3}), `{"DuplicateInstruction":3}`},
		{"insufficient funds for rent", concat(u32le(31), []byte{4}), `{"InsufficientFundsForRent":{"account_index":4}}`},
		{"program execution temporarily restricted", concat(u32le(35), []byte{7}), `{"ProgramExecutionTemporarilyRestricted":{"account_index":7}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := DecodeTransactionError(tt.data)
			require.NoError(t, err)
			assert.JSONEq(t, tt.want, got)
		})
	}
}

func TestDecodeTransactionError_Invalid(t *testing.T) {
	tests := []struct {
		name string
		data []byte
	}{
		{"empty", nil},
		{"short tag", []byte{0, 0}},
		{"unknown transaction variant", u32le(39)},
		{"unknown instruction variant", concat(u32le(8), []byte{0}, u32le(54))},
		{"truncated instruction error", concat(u32le(8), []byte{0})},
		{"truncated custom code", concat(u32le(8), []byte{0}, u32le(25), []byte{1, 2})},
		{"trailing bytes", concat(u32le(0), []byte{1})},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := DecodeTransactionError(tt.data)
			assert.Error(t, err)
		})
	}
}
