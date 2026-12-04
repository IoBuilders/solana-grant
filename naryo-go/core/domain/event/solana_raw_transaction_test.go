//go:build test

package event

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

func TestSolanaTransaction_ToSolanaRawTransactionEvent(t *testing.T) {
	nodeID := uuid.New()
	tx, err := NewSolanaTransaction(nodeID, "sig", 42, nil, nil, nil, nil)
	assert.NoError(t, err)

	txEvent := tx.ToSolanaRawTransactionEvent()
	assert.Equal(t, TypeRawTransaction, txEvent.EventType())
	assert.Equal(t, nodeID, txEvent.NodeID())
	assert.Equal(t, "sig", txEvent.Id())
	assert.False(t, txEvent.HasError())
}

func TestSolanaRawTransactionEvent_New(t *testing.T) {
	nodeID := uuid.New()
	instructions := []InstructionData{{ProgramID: "prog", Data: []byte{1, 2}, Accounts: []string{"acc"}}}
	accounts := []string{"acc-1", "acc-2"}
	logs := []string{"log line"}

	t.Run("Valid", func(t *testing.T) {
		tx, err := NewSolanaRawTransactionEvent(nodeID, "sig", 42, instructions, accounts, logs, nil)
		assert.NoError(t, err)
		assert.Equal(t, uuid.NewSHA1(nodeID, []byte(TypeRawTransaction.String()+tx.Signature())), tx.EventID())
		assert.Equal(t, TypeRawTransaction, tx.EventType())
		assert.Equal(t, nodeID, tx.NodeID())
		assert.Equal(t, "sig", tx.Id())
		assert.Equal(t, "sig", tx.Signature())
		assert.Equal(t, uint64(42), tx.Slot())
		assert.Equal(t, instructions, tx.Instructions())
		assert.Equal(t, accounts, tx.Accounts())
		assert.Equal(t, logs, tx.Logs())
		assert.False(t, tx.HasError())
		assert.Nil(t, tx.DecodedReason())
	})

	t.Run("WithError", func(t *testing.T) {
		tx, err := NewSolanaRawTransactionEvent(nodeID, "sig", 42, instructions, accounts, logs, new("insufficient funds"))
		assert.NoError(t, err)
		assert.True(t, tx.HasError())
	})

	t.Run("NilSlicesNormalized", func(t *testing.T) {
		tx, err := NewSolanaRawTransactionEvent(nodeID, "sig", 42, nil, nil, nil, nil)
		assert.NoError(t, err)
		assert.Equal(t, []InstructionData{}, tx.Instructions())
		assert.Equal(t, []string{}, tx.Accounts())
		assert.Equal(t, []string{}, tx.Logs())
	})

	t.Run("NilNodeID", func(t *testing.T) {
		_, err := NewSolanaRawTransactionEvent(uuid.Nil, "sig", 42, instructions, accounts, logs, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("EmptySignature", func(t *testing.T) {
		_, err := NewSolanaRawTransactionEvent(nodeID, "", 42, instructions, accounts, logs, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})
}
