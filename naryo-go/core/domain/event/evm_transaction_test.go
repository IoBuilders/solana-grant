//go:build test

package event

import (
	"math/big"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

const (
	evmBlockHash = "0xb1"
	evmTxHash    = "0xt1"
	evmFrom      = "0x5aAeb6053F3E94C9b9A09f33669435E7Ef1BeAed"
	evmTo        = "0xfB6916095ca1df60bB79Ce92cE3Ea74c37c5d359"
)

// newEvmTransaction builds a valid EvmTransaction for nodeID with hash,
// reverted with revertReason when it isn't nil.
func newEvmTransaction(t *testing.T, nodeID uuid.UUID, hash string, revertReason *string) EvmTransaction {
	t.Helper()
	tx, err := NewEvmTransaction(nodeID, evmBlockHash, 10, 1700000000, big.NewInt(1), evmFrom, strPtr(evmTo),
		21000, big.NewInt(3), big.NewInt(1), big.NewInt(5), hash, strPtr("0x"), 7, 2, 2, big.NewInt(100),
		"0x00", nil, revertReason)
	require.NoError(t, err)
	return tx
}

func TestEvmTransaction_New(t *testing.T) {
	nodeID := uuid.New()
	log, err := NewLog(nodeID, evmTo, []string{"0xtopic"}, "0xdata", 10, evmBlockHash, evmTxHash, 2, 0, false)
	require.NoError(t, err)
	logs := []Log{log}

	newTx := func(nodeID uuid.UUID, blockHash, from, hash string) (EvmTransaction, error) {
		return NewEvmTransaction(nodeID, blockHash, 10, 1700000000, big.NewInt(1), from, strPtr(evmTo),
			21000, big.NewInt(3), big.NewInt(1), big.NewInt(5), hash, strPtr("0xabcd"), 7, 2, 2, big.NewInt(100),
			"0x00", logs, nil)
	}

	t.Run("Valid", func(t *testing.T) {
		tx, err := newTx(nodeID, evmBlockHash, evmFrom, evmTxHash)
		require.NoError(t, err)
		assert.Equal(t, nodeID, tx.NodeID())
		assert.Equal(t, evmTxHash, tx.Id())
		assert.Equal(t, evmTxHash, tx.Hash())
		assert.Equal(t, evmBlockHash, tx.BlockHash())
		assert.Equal(t, uint64(10), tx.BlockNumber())
		assert.Equal(t, uint64(1700000000), tx.BlockTimestamp())
		assert.Equal(t, big.NewInt(1), tx.ChainID())
		assert.Equal(t, evmFrom, tx.From())
		assert.Equal(t, strPtr(evmTo), tx.To())
		assert.Equal(t, uint64(21000), tx.Gas())
		assert.Equal(t, big.NewInt(3), tx.GasPrice())
		assert.Equal(t, big.NewInt(1), tx.MaxPriorityFeePerGas())
		assert.Equal(t, big.NewInt(5), tx.MaxFeePerGas())
		assert.Equal(t, strPtr("0xabcd"), tx.Input())
		assert.Equal(t, uint64(7), tx.Nonce())
		assert.Equal(t, uint64(2), tx.TransactionIndex())
		assert.Equal(t, uint8(2), tx.TransactionType())
		assert.Equal(t, big.NewInt(100), tx.Value())
		assert.Equal(t, "0x00", tx.LogsBloom())
		assert.Equal(t, logs, tx.Logs())
		assert.Nil(t, tx.RevertReason())
		assert.False(t, tx.HasError())
	})

	// A contract creation has no recipient
	t.Run("NilTo", func(t *testing.T) {
		tx, err := NewEvmTransaction(nodeID, evmBlockHash, 10, 0, nil, evmFrom, nil, 0, nil, nil, nil, evmTxHash, nil, 0, 0, 0, nil, "", nil, nil)
		require.NoError(t, err)
		assert.Nil(t, tx.To())
	})

	t.Run("Reverted", func(t *testing.T) {
		tx := newEvmTransaction(t, nodeID, evmTxHash, strPtr("execution reverted"))
		assert.True(t, tx.HasError())
		assert.Equal(t, strPtr("execution reverted"), tx.RevertReason())
	})

	t.Run("NilNodeID", func(t *testing.T) {
		_, err := newTx(uuid.Nil, evmBlockHash, evmFrom, evmTxHash)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
		assert.ErrorContains(t, err, "NodeID")
	})

	t.Run("EmptyBlockHash", func(t *testing.T) {
		_, err := newTx(nodeID, "", evmFrom, evmTxHash)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
		assert.ErrorContains(t, err, "BlockHash")
	})

	t.Run("EmptyFrom", func(t *testing.T) {
		_, err := newTx(nodeID, evmBlockHash, "", evmTxHash)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
		assert.ErrorContains(t, err, "From")
	})

	t.Run("EmptyHash", func(t *testing.T) {
		_, err := newTx(nodeID, evmBlockHash, evmFrom, "")
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
		assert.ErrorContains(t, err, "Hash")
	})
}

func TestEvmTransaction_ToEvmTransactionEvent(t *testing.T) {
	nodeID := uuid.New()
	tx := newEvmTransaction(t, nodeID, evmTxHash, nil)

	evt := tx.ToEvmTransactionEvent()

	assert.Equal(t, uuid.NewSHA1(nodeID, []byte(evmTxHash)), evt.EventID())
	assert.Equal(t, TypeTransaction, evt.EventType())
	assert.Equal(t, nodeID, evt.NodeID())
	assert.Equal(t, evmTxHash, evt.Id())
	assert.False(t, evt.HasError())
	assert.Equal(t, tx, evt.EvmTransaction)
}

func TestEvmTransactionEvent_New(t *testing.T) {
	nodeID := uuid.New()

	t.Run("Valid", func(t *testing.T) {
		evt, err := NewEvmTransactionEvent(nodeID, evmBlockHash, 10, 1700000000, big.NewInt(1), evmFrom, strPtr(evmTo),
			21000, big.NewInt(3), big.NewInt(1), big.NewInt(5), evmTxHash, strPtr("0x"), 7, 2, 2, big.NewInt(100),
			"0x00", nil, strPtr("execution reverted"))
		require.NoError(t, err)
		assert.Equal(t, TypeTransaction, evt.EventType())
		assert.Equal(t, uuid.NewSHA1(nodeID, []byte(evmTxHash)), evt.EventID())
		assert.Equal(t, nodeID, evt.NodeID())
		assert.Equal(t, evmTxHash, evt.Id())
		assert.True(t, evt.HasError())
	})

	// The transaction's own validation applies
	t.Run("InvalidTransaction", func(t *testing.T) {
		_, err := NewEvmTransactionEvent(nodeID, evmBlockHash, 10, 1700000000, nil, evmFrom, nil,
			0, nil, nil, nil, "", nil, 0, 0, 0, nil, "", nil, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
		assert.ErrorContains(t, err, "Hash")
	})
}

func TestLog_New(t *testing.T) {
	nodeID := uuid.New()
	topics := []string{"0xddf252ad", "0x01"}

	t.Run("Valid", func(t *testing.T) {
		l, err := NewLog(nodeID, evmTo, topics, "0xdata", 10, evmBlockHash, evmTxHash, 2, 5, true)
		require.NoError(t, err)
		assert.Equal(t, nodeID, l.NodeID())
		assert.Equal(t, evmTo, l.Address())
		assert.Equal(t, topics, l.Topics())
		assert.Equal(t, "0xdata", l.Data())
		assert.Equal(t, uint64(10), l.BlockNumber())
		assert.Equal(t, evmBlockHash, l.BlockHash())
		assert.Equal(t, evmTxHash, l.TransactionHash())
		assert.Equal(t, uint64(2), l.TransactionIndex())
		assert.Equal(t, uint64(5), l.Index())
		assert.True(t, l.Removed())
	})

	t.Run("NilNodeID", func(t *testing.T) {
		_, err := NewLog(uuid.Nil, evmTo, topics, "0xdata", 10, evmBlockHash, evmTxHash, 2, 5, false)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
		assert.ErrorContains(t, err, "NodeID")
	})

	t.Run("EmptyAddress", func(t *testing.T) {
		_, err := NewLog(nodeID, "", topics, "0xdata", 10, evmBlockHash, evmTxHash, 2, 5, false)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
		assert.ErrorContains(t, err, "Address")
	})

	t.Run("EmptyBlockHash", func(t *testing.T) {
		_, err := NewLog(nodeID, evmTo, topics, "0xdata", 10, "", evmTxHash, 2, 5, false)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
		assert.ErrorContains(t, err, "BlockHash")
	})

	t.Run("EmptyTransactionHash", func(t *testing.T) {
		_, err := NewLog(nodeID, evmTo, topics, "0xdata", 10, evmBlockHash, "", 2, 5, false)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
		assert.ErrorContains(t, err, "TransactionHash")
	})
}
