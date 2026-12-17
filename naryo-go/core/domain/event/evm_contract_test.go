//go:build test

package event

import (
	"math/big"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
)

func TestEvmContractEvent_New(t *testing.T) {
	nodeID := uuid.New()
	filterID := uuid.New()
	amount, err := parameter.NewEvmUintParameter(0, big.NewInt(100), 256)
	require.NoError(t, err)
	parameters := []parameter.ContractEventParameter{amount}

	t.Run("Valid", func(t *testing.T) {
		evt, err := NewEvmContractEvent(nodeID, filterID, evmTo, evmBlockHash, 10, 3, parameters, "Transfer", common.CommitmentFinalized)
		require.NoError(t, err)
		assert.Equal(t, uuid.NewSHA1(nodeID, []byte(evmBlockHash+strconv.Itoa(3)+"Transfer")), evt.EventID())
		assert.Equal(t, TypeContract, evt.EventType())
		assert.Equal(t, nodeID, evt.NodeID())
		assert.Equal(t, filterID, evt.FilterID())
		assert.Equal(t, parameters, evt.Parameters())
		assert.Equal(t, "Transfer", evt.EventName())
		assert.Equal(t, common.CommitmentFinalized, evt.Commitment())
		// The ContractEvent accessors map to the EVM fields
		assert.Equal(t, evmTo, evt.ProgramID(), "ProgramID is the contract address")
		assert.Equal(t, evmBlockHash, evt.Signature(), "Signature is the block hash")
		assert.Equal(t, uint64(10), evt.Slot(), "Slot is the block number")
		assert.Equal(t, 3, evt.Index(), "Index is the log index")
	})

	t.Run("NilParametersNormalized", func(t *testing.T) {
		evt, err := NewEvmContractEvent(nodeID, filterID, evmTo, evmBlockHash, 10, 3, nil, "Transfer", common.CommitmentConfirmed)
		require.NoError(t, err)
		assert.Equal(t, []parameter.ContractEventParameter{}, evt.Parameters())
	})

	tests := map[string]struct {
		nodeID          uuid.UUID
		filterID        uuid.UUID
		contractAddress string
		blockhash       string
		eventName       string
		commitment      common.Commitment
		field           string
	}{
		"NilNodeID":            {nodeID: uuid.Nil, filterID: filterID, contractAddress: evmTo, blockhash: evmBlockHash, eventName: "Transfer", commitment: common.CommitmentConfirmed, field: "NodeID"},
		"NilFilterID":          {nodeID: nodeID, filterID: uuid.Nil, contractAddress: evmTo, blockhash: evmBlockHash, eventName: "Transfer", commitment: common.CommitmentConfirmed, field: "FilterID"},
		"EmptyContractAddress": {nodeID: nodeID, filterID: filterID, contractAddress: "", blockhash: evmBlockHash, eventName: "Transfer", commitment: common.CommitmentConfirmed, field: "ContractAddress"},
		"EmptyBlockhash":       {nodeID: nodeID, filterID: filterID, contractAddress: evmTo, blockhash: "", eventName: "Transfer", commitment: common.CommitmentConfirmed, field: "BlockHash"},
		"EmptyEventName":       {nodeID: nodeID, filterID: filterID, contractAddress: evmTo, blockhash: evmBlockHash, eventName: "", commitment: common.CommitmentConfirmed, field: "EventName"},
		"InvalidCommitment":    {nodeID: nodeID, filterID: filterID, contractAddress: evmTo, blockhash: evmBlockHash, eventName: "Transfer", commitment: common.Commitment("BOGUS"), field: "Commitment"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := NewEvmContractEvent(tc.nodeID, tc.filterID, tc.contractAddress, tc.blockhash, 10, 3, parameters, tc.eventName, tc.commitment)
			assert.ErrorIs(t, err, domainerrors.ErrValidation)
			assert.ErrorContains(t, err, tc.field)
		})
	}
}
