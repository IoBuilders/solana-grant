//go:build test

package slotprocessor

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/interactor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/trigger"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/block"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
)

// --- stubs ---

type stubEvent struct{}

func (stubEvent) EventID() uuid.UUID    { return uuid.New() }
func (stubEvent) EventType() event.Type { return event.TypeBlock }
func (stubEvent) NodeID() uuid.UUID     { return uuid.Nil }

// fakeBlockInteractor is a hand-written test double for interactor.BlockInteractor.
// GetBlock returns err if set, block otherwise, and counts its calls. The
// trigger never calls GetCurrentBlockNumber or GetBlocks, so they are unused stubs.
type fakeBlockInteractor struct {
	block block.Block
	err   error
	calls int
}

func (i *fakeBlockInteractor) Type() interactor.Type { return interactor.TypeBlock }

func (i *fakeBlockInteractor) GetBlock(context.Context, uint64) (block.Block, error) {
	i.calls++
	if i.err != nil {
		return nil, i.err
	}
	return i.block, nil
}

func (i *fakeBlockInteractor) GetCurrentBlockNumber(context.Context) (uint64, error) { return 0, nil }

func (i *fakeBlockInteractor) GetBlocks(context.Context, uint64, uint64) ([]uint64, error) {
	return nil, nil
}

// fakeDispatcher is a hand-written test double for dispatch.Dispatcher.
type fakeDispatcher struct {
	dispatched []event.Event
}

func (d *fakeDispatcher) Dispatch(_ context.Context, e event.Event) error {
	d.dispatched = append(d.dispatched, e)
	return nil
}

func (d *fakeDispatcher) AddTrigger(trigger.Trigger) {}

// EventTriggers and DecodeEvent are not used by these tests.
func (d *fakeDispatcher) EventTriggers(event.Event) map[string]trigger.Trigger { return nil }
func (d *fakeDispatcher) DecodeEvent(eventType string, _ []byte) (event.Event, error) {
	return nil, errors.New("fakeDispatcher: DecodeEvent not supported: " + eventType)
}

func mustSlotEvent(t *testing.T, nodeID uuid.UUID, slot uint64) event.SlotEvent {
	t.Helper()
	e, err := event.NewSlotEvent(nodeID, slot, time.Now())
	require.NoError(t, err)
	return e
}

// --- tests ---

func TestSlotProcessorPermanentTrigger_Process_DispatchesBlockEvent(t *testing.T) {
	nodeID := uuid.New()
	blockTime := time.Unix(1_700_000_000, 0)
	b := &block.SolanaBlock{
		Slot:      42,
		Blockhash: "hash",
		BlockTime: &blockTime,
		Transactions: []block.SolanaTransaction{
			{
				Signature:    "sig",
				Instructions: []block.Instruction{{ProgramID: "prog", Data: []byte{1, 2}, Accounts: []string{"acc"}}},
				Logs:         []string{"log line"},
			},
		},
	}
	blockInteractor := &fakeBlockInteractor{block: b}
	dispatcher := &fakeDispatcher{}
	trg := NewSlotProcessorPermanentTrigger(blockInteractor, dispatcher)

	err := trg.Process(context.Background(), mustSlotEvent(t, nodeID, 42))

	require.NoError(t, err)
	require.Len(t, dispatcher.dispatched, 1)

	blockEvent, ok := dispatcher.dispatched[0].(event.SolanaBlockEvent)
	require.True(t, ok)
	assert.Equal(t, nodeID, blockEvent.NodeID())
	assert.Equal(t, uint64(42), blockEvent.Slot())
	assert.Equal(t, "hash", blockEvent.Blockhash())
	require.NotNil(t, blockEvent.BlockTime())
	assert.Equal(t, blockTime.Unix(), *blockEvent.BlockTime())

	transactions := blockEvent.Transactions()
	require.Len(t, transactions, 1)
	tx, ok := transactions[0].(event.SolanaTransaction)
	require.True(t, ok)
	assert.Equal(t, "sig", tx.Signature())
	assert.Equal(t, uint64(42), tx.Slot())
	assert.Equal(t, []event.InstructionData{{ProgramID: "prog", Data: []byte{1, 2}, Accounts: []string{"acc"}}}, tx.Instructions())
	assert.Equal(t, []string{"log line"}, tx.Logs())
}

func TestSlotProcessorPermanentTrigger_Process_GetBlockError_ReturnsError(t *testing.T) {
	blockInteractor := &fakeBlockInteractor{err: errors.New("rpc failed")}
	dispatcher := &fakeDispatcher{}
	trg := NewSlotProcessorPermanentTrigger(blockInteractor, dispatcher)

	err := trg.Process(context.Background(), mustSlotEvent(t, uuid.New(), 42))

	require.Error(t, err)
	assert.Empty(t, dispatcher.dispatched)
	assert.Equal(t, 1, blockInteractor.calls, "GetBlock must be attempted exactly once")
}

func TestSlotProcessorPermanentTrigger_Process_SlotSkipped_ReturnsNilWithoutDispatch(t *testing.T) {
	blockInteractor := &fakeBlockInteractor{err: fmt.Errorf("rpc: %w", block.ErrSlotSkipped)}
	dispatcher := &fakeDispatcher{}
	trg := NewSlotProcessorPermanentTrigger(blockInteractor, dispatcher)

	err := trg.Process(context.Background(), mustSlotEvent(t, uuid.New(), 42))

	require.NoError(t, err)
	assert.Empty(t, dispatcher.dispatched)
	assert.Equal(t, 1, blockInteractor.calls, "GetBlock must be attempted exactly once")
}

// A block the node reports as not yet available must surface as an error
// wrapping ErrBlockNotAvailable after a single attempt — retrying is the
// caller's concern, and only an actual SlotSkipped response is a silent skip.
func TestSlotProcessorPermanentTrigger_Process_BlockNotAvailable_ReturnsErrorWithoutRetry(t *testing.T) {
	blockInteractor := &fakeBlockInteractor{err: fmt.Errorf("rpc: %w", block.ErrBlockNotAvailable)}
	dispatcher := &fakeDispatcher{}
	trg := NewSlotProcessorPermanentTrigger(blockInteractor, dispatcher)

	err := trg.Process(context.Background(), mustSlotEvent(t, uuid.New(), 42))

	require.Error(t, err)
	assert.ErrorIs(t, err, block.ErrBlockNotAvailable)
	assert.Empty(t, dispatcher.dispatched)
	assert.Equal(t, 1, blockInteractor.calls, "GetBlock must be attempted exactly once")
}

func TestSlotProcessorPermanentTrigger_Process_MappingError_ReturnsError(t *testing.T) {
	b := &block.SolanaBlock{Slot: 42, Blockhash: ""}
	blockInteractor := &fakeBlockInteractor{block: b}
	dispatcher := &fakeDispatcher{}
	trg := NewSlotProcessorPermanentTrigger(blockInteractor, dispatcher)

	err := trg.Process(context.Background(), mustSlotEvent(t, uuid.New(), 42))

	require.Error(t, err)
	assert.Empty(t, dispatcher.dispatched)
}

// Only a non-nil *block.SolanaBlock can be mapped to a SolanaBlockEvent.
// block.Block is closed, so a test can't return another chain's block, only a
// nil one: either a nil interface or a nil *block.SolanaBlock wrapped in it.
func TestSlotProcessorPermanentTrigger_Process_NotASolanaBlock_ReturnsError(t *testing.T) {
	tests := map[string]block.Block{
		"NilBlock":              nil,
		"NilSolanaBlockPointer": (*block.SolanaBlock)(nil),
	}
	for name, b := range tests {
		t.Run(name, func(t *testing.T) {
			blockInteractor := &fakeBlockInteractor{block: b}
			dispatcher := &fakeDispatcher{}
			trg := NewSlotProcessorPermanentTrigger(blockInteractor, dispatcher)

			err := trg.Process(context.Background(), mustSlotEvent(t, uuid.New(), 42))

			require.ErrorContains(t, err, "unexpected block type")
			assert.Empty(t, dispatcher.dispatched)
			assert.Equal(t, 1, blockInteractor.calls, "GetBlock must be attempted exactly once")
		})
	}
}

func TestSlotProcessorPermanentTrigger_Process_IgnoresUnsupportedEvent(t *testing.T) {
	blockInteractor := &fakeBlockInteractor{}
	dispatcher := &fakeDispatcher{}
	trg := NewSlotProcessorPermanentTrigger(blockInteractor, dispatcher)

	err := trg.Process(context.Background(), stubEvent{})

	require.NoError(t, err)
	assert.Empty(t, dispatcher.dispatched)
}

func TestSlotProcessorPermanentTrigger_Supports(t *testing.T) {
	trg := NewSlotProcessorPermanentTrigger(&fakeBlockInteractor{}, &fakeDispatcher{})

	assert.True(t, trg.Supports(mustSlotEvent(t, uuid.New(), 42)))
	assert.False(t, trg.Supports(stubEvent{}))
}
