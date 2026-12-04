//go:build test

package common

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCommitment_IsValid(t *testing.T) {
	for _, c := range AllCommitments() {
		assert.True(t, c.IsValid(), c.String())
	}
	for _, c := range []Commitment{"", "PROCESSED", "confirmed", "BOGUS"} {
		assert.False(t, c.IsValid(), c.String())
	}
}

func TestAllCommitments(t *testing.T) {
	assert.Equal(t, []Commitment{CommitmentUnconfirmed, CommitmentConfirmed, CommitmentFinalized}, AllCommitments())
}

func TestCommitment_SolanaForkMargin(t *testing.T) {
	assert.Equal(t, SolanaProcessedForkDepth, CommitmentUnconfirmed.SolanaForkMargin())
	assert.Equal(t, uint64(0), CommitmentConfirmed.SolanaForkMargin())
	assert.Equal(t, uint64(0), CommitmentFinalized.SolanaForkMargin())
}
