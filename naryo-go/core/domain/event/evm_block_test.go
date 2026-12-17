//go:build test

package event

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

func TestEvmBlockEvent_New(t *testing.T) {
	nodeID := uuid.New()

	t.Run("Valid", func(t *testing.T) {
		transactions := []EvmTransaction{
			newEvmTransaction(t, nodeID, "0xt1", nil),
			newEvmTransaction(t, nodeID, "0xt2", strPtr("execution reverted")),
		}

		block, err := NewEvmBlockEvent(nodeID, evmBlockHash, "0x00", 512, 42000, 1700000000, transactions)
		require.NoError(t, err)
		assert.Equal(t, uuid.NewSHA1(nodeID, []byte(evmBlockHash)), block.EventID())
		assert.Equal(t, TypeBlock, block.EventType())
		assert.Equal(t, nodeID, block.NodeID())
		assert.Equal(t, evmBlockHash, block.Hash())
		assert.Equal(t, "0x00", block.LogsBloom())
		assert.Equal(t, uint64(512), block.Size())
		assert.Equal(t, uint64(42000), block.GasUsed())
		assert.Equal(t, uint64(1700000000), block.Timestamp())
		assert.Equal(t, transactions, block.EvmTransactions())
	})

	t.Run("TransactionsAsBlockTransactions", func(t *testing.T) {
		transactions := []EvmTransaction{
			newEvmTransaction(t, nodeID, "0xt1", nil),
			newEvmTransaction(t, nodeID, "0xt2", strPtr("execution reverted")),
		}
		block, err := NewEvmBlockEvent(nodeID, evmBlockHash, "0x00", 512, 42000, 1700000000, transactions)
		require.NoError(t, err)

		blockTransactions := block.Transactions()

		require.Len(t, blockTransactions, 2)
		assert.Equal(t, "0xt1", blockTransactions[0].Id())
		assert.False(t, blockTransactions[0].HasError())
		assert.Equal(t, "0xt2", blockTransactions[1].Id())
		assert.True(t, blockTransactions[1].HasError())
	})

	t.Run("NilTransactionsNormalized", func(t *testing.T) {
		block, err := NewEvmBlockEvent(nodeID, evmBlockHash, "0x00", 512, 0, 1700000000, nil)
		require.NoError(t, err)
		assert.Equal(t, []EvmTransaction{}, block.EvmTransactions())
		assert.Empty(t, block.Transactions())
	})

	t.Run("NilNodeID", func(t *testing.T) {
		_, err := NewEvmBlockEvent(uuid.Nil, evmBlockHash, "0x00", 512, 0, 1700000000, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
		assert.ErrorContains(t, err, "NodeID")
	})

	t.Run("EmptyHash", func(t *testing.T) {
		_, err := NewEvmBlockEvent(nodeID, "", "0x00", 512, 0, 1700000000, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
		assert.ErrorContains(t, err, "Hash")
	})
}
