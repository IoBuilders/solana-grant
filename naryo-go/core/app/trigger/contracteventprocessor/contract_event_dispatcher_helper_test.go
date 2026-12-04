//go:build test

package contracteventprocessor

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
)

func TestContractEventDispatcherHelper_Execute_DispatchesContractEvent(t *testing.T) {
	nodeID := uuid.New()
	filterID := uuid.New()
	dispatcher := &fakeDispatcher{}
	helper := NewContractEventDispatcherHelper(dispatcher)

	err := helper.Execute(
		context.Background(),
		nodeID,
		filterID,
		"program-id",
		"signature",
		42,
		0,
		[]parameter.ContractEventParameter{},
		"EventName",
		common.CommitmentConfirmed,
	)

	require.NoError(t, err)
	require.Len(t, dispatcher.dispatched, 1)

	contractEvent, ok := dispatcher.dispatched[0].(event.SolanaContractEvent)
	require.True(t, ok)
	assert.Equal(t, nodeID, contractEvent.NodeID())
	assert.Equal(t, filterID, contractEvent.FilterID())
	assert.Equal(t, "program-id", contractEvent.ProgramID())
	assert.Equal(t, "signature", contractEvent.Signature())
	assert.Equal(t, uint64(42), contractEvent.Slot())
	assert.Equal(t, "EventName", contractEvent.EventName())
	assert.Equal(t, common.CommitmentConfirmed, contractEvent.Commitment())
}

func TestContractEventDispatcherHelper_Execute_InvalidData_ReturnsErrorWithoutDispatching(t *testing.T) {
	dispatcher := &fakeDispatcher{}
	helper := NewContractEventDispatcherHelper(dispatcher)

	err := helper.Execute(
		context.Background(),
		uuid.New(),
		uuid.New(),
		"",
		"signature",
		42,
		0,
		nil,
		"EventName",
		common.CommitmentConfirmed,
	)

	require.Error(t, err)
	assert.Empty(t, dispatcher.dispatched)
}
