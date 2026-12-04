//go:build test

package event

import (
	"math/big"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
)

func TestSolanaContractEvent_New(t *testing.T) {
	nodeID := uuid.New()
	filterID := uuid.New()
	amount, err := parameter.NewSolanaUintParameter(0, big.NewInt(100), 64)
	assert.NoError(t, err)
	parameters := []parameter.ContractEventParameter{amount}

	t.Run("Valid", func(t *testing.T) {
		evt, err := NewSolanaContractEvent(nodeID, filterID, "prog", "sig", 10, 0, parameters, "Transfer", common.CommitmentConfirmed)
		assert.NoError(t, err)
		assert.Equal(t, uuid.NewSHA1(nodeID, []byte(evt.Signature()+strconv.Itoa(evt.Index())+evt.EventName())), evt.EventID())
		assert.Equal(t, TypeContract, evt.EventType())
		assert.Equal(t, nodeID, evt.NodeID())
		assert.Equal(t, filterID, evt.FilterID())
		assert.Equal(t, parameters, evt.Parameters())
		assert.Equal(t, "prog", evt.ProgramID())
		assert.Equal(t, "sig", evt.Signature())
		assert.Equal(t, uint64(10), evt.Slot())
		assert.Equal(t, "Transfer", evt.EventName())
		assert.Equal(t, common.CommitmentConfirmed, evt.Commitment())
	})

	t.Run("NilFilterID", func(t *testing.T) {
		_, err := NewSolanaContractEvent(nodeID, uuid.Nil, "prog", "sig", 10, 0, parameters, "Transfer", common.CommitmentConfirmed)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("NilParametersNormalized", func(t *testing.T) {
		evt, err := NewSolanaContractEvent(nodeID, filterID, "prog", "sig", 10, 0, nil, "Transfer", common.CommitmentConfirmed)
		assert.NoError(t, err)
		assert.Equal(t, []parameter.ContractEventParameter{}, evt.Parameters())
	})

	t.Run("NilNodeID", func(t *testing.T) {
		_, err := NewSolanaContractEvent(uuid.Nil, filterID, "prog", "sig", 10, 0, parameters, "Transfer", common.CommitmentConfirmed)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("EmptyProgramID", func(t *testing.T) {
		_, err := NewSolanaContractEvent(nodeID, filterID, "", "sig", 10, 0, parameters, "Transfer", common.CommitmentConfirmed)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("EmptySignature", func(t *testing.T) {
		_, err := NewSolanaContractEvent(nodeID, filterID, "prog", "", 10, 0, parameters, "Transfer", common.CommitmentConfirmed)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("EmptyEventName", func(t *testing.T) {
		_, err := NewSolanaContractEvent(nodeID, filterID, "prog", "sig", 10, 0, parameters, "", common.CommitmentConfirmed)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("InvalidCommitment", func(t *testing.T) {
		_, err := NewSolanaContractEvent(nodeID, filterID, "prog", "sig", 10, 0, parameters, "Transfer", common.Commitment("BOGUS"))
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})
}
