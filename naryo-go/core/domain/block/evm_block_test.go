//go:build test

package block

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestEvmBlock_NumberAndHash(t *testing.T) {
	var b Block = &EvmBlock{BlockNumber: 42, BlockHash: "0x2a"}

	assert.Equal(t, uint64(42), b.Number())
	assert.Equal(t, "0x2a", b.Hash())
}

func TestEvmReceipt_HasError(t *testing.T) {
	success, failure := uint64(1), uint64(0)

	assert.False(t, EvmReceipt{Status: &success}.HasError())
	assert.True(t, EvmReceipt{Status: &failure}.HasError())
	assert.False(t, EvmReceipt{}.HasError(), "a receipt without status is not a failure")
}
