//go:build test

package trigger

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/store"
)

// fakeLatestBlockStore is a hand-written test double for
// store.LatestBlockStore (core/app/store). It records Advance calls, and
// Save calls separately so tests can assert the trigger never uses Save.
type fakeLatestBlockStore struct {
	saved    []event.Event
	advanced []advanceCall
	err      error
}

type advanceCall struct {
	nodeID uuid.UUID
	slot   uint64
}

func (s *fakeLatestBlockStore) Save(_ context.Context, data event.Event) error {
	s.saved = append(s.saved, data)
	return nil
}

func (s *fakeLatestBlockStore) Supports(store.Type, reflect.Type) bool { return false }

func (s *fakeLatestBlockStore) Get(context.Context, uuid.UUID) (uint64, time.Time, error) {
	return 0, time.Now(), nil
}

func (s *fakeLatestBlockStore) Advance(_ context.Context, nodeID uuid.UUID, slot uint64) error {
	if s.err != nil {
		return s.err
	}
	s.advanced = append(s.advanced, advanceCall{nodeID: nodeID, slot: slot})
	return nil
}

func TestLatestBlockStorePermanentTrigger_Process_AdvancesLatestBlockStoreToBlockSlot(t *testing.T) {
	latestBlockStore := &fakeLatestBlockStore{}
	e := mustSolanaBlockEvent(t)
	trg := NewLatestBlockStorePermanentTrigger(latestBlockStore)

	err := trg.Process(context.Background(), e)

	require.NoError(t, err)
	assert.Equal(t, []advanceCall{{nodeID: e.NodeID(), slot: e.Slot()}}, latestBlockStore.advanced)
	assert.Empty(t, latestBlockStore.saved, "the latest block is advanced, never saved wholesale")
}

func TestLatestBlockStorePermanentTrigger_Process_UnrecognizedEventKind_DoesNothing(t *testing.T) {
	latestBlockStore := &fakeLatestBlockStore{}
	slotEvent, err := event.NewSlotEvent(uuid.New(), 1, time.Now())
	require.NoError(t, err)
	trg := NewLatestBlockStorePermanentTrigger(latestBlockStore)

	err = trg.Process(context.Background(), slotEvent)

	require.NoError(t, err)
	assert.Empty(t, latestBlockStore.advanced)
}

func TestLatestBlockStorePermanentTrigger_Process_AdvanceError_IsPropagated(t *testing.T) {
	advanceErr := errors.New("advance failed")
	latestBlockStore := &fakeLatestBlockStore{err: advanceErr}
	e := mustSolanaBlockEvent(t)
	trg := NewLatestBlockStorePermanentTrigger(latestBlockStore)

	err := trg.Process(context.Background(), e)

	assert.ErrorIs(t, err, advanceErr)
}

func TestLatestBlockStorePermanentTrigger_Supports(t *testing.T) {
	trg := NewLatestBlockStorePermanentTrigger(&fakeLatestBlockStore{})

	assert.True(t, trg.Supports(mustSolanaBlockEvent(t)))

	slotEvent, err := event.NewSlotEvent(uuid.New(), 1, time.Now())
	require.NoError(t, err)
	assert.False(t, trg.Supports(slotEvent))
	rawTx, err := event.NewSolanaRawTransactionEvent(uuid.New(), "sig", 1, nil, nil, nil, nil)
	require.NoError(t, err)
	assert.False(t, trg.Supports(rawTx), "a GRPC node's latest slot is written by its slot checkpoint")
}

func TestLatestBlockStorePermanentTrigger_Process_RawTransactionEvent_DoesNothing(t *testing.T) {
	latestBlockStore := &fakeLatestBlockStore{}
	rawTx, err := event.NewSolanaRawTransactionEvent(uuid.New(), "sig", 1, nil, nil, nil, nil)
	require.NoError(t, err)
	trg := NewLatestBlockStorePermanentTrigger(latestBlockStore)

	err = trg.Process(context.Background(), rawTx)

	require.NoError(t, err)
	assert.Empty(t, latestBlockStore.advanced)
}
