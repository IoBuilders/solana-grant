//go:build test

package block

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSolanaBlock_NumberAndHash(t *testing.T) {
	var b Block = &SolanaBlock{Slot: 42, Blockhash: "hash-42"}

	assert.Equal(t, uint64(42), b.Number())
	assert.Equal(t, "hash-42", b.Hash())
}
