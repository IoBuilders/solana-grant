//go:build test

package subscription

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/interactor"
	appstore "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/store"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/block"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/node"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/store"
)

// --- stubs ---

// fakeBlockInteractor is a hand-written test double for interactor.BlockInteractor.
// GetBlocks lists every slot in the requested range, unless blocks is set
// (even to an empty, non-nil slice), in which case it lists only the slots
// of blocks within the range; it returns blocksErr if set. Every GetBlocks
// range is recorded in blocksCalls.
type fakeBlockInteractor struct {
	slot    uint64
	slotErr error

	blocks      []uint64
	blocksErr   error
	blocksCalls [][2]uint64
}

func (i *fakeBlockInteractor) Type() interactor.Type { return interactor.TypeBlock }

func (i *fakeBlockInteractor) GetBlock(context.Context, uint64) (block.Block, error) {
	return nil, nil
}

func (i *fakeBlockInteractor) GetCurrentBlockNumber(context.Context) (uint64, error) {
	if i.slotErr != nil {
		return 0, i.slotErr
	}
	return i.slot, nil
}

func (i *fakeBlockInteractor) GetBlocks(_ context.Context, startSlot, endSlot uint64) ([]uint64, error) {
	i.blocksCalls = append(i.blocksCalls, [2]uint64{startSlot, endSlot})
	if i.blocksErr != nil {
		return nil, i.blocksErr
	}
	var slots []uint64
	if i.blocks == nil {
		for slot := startSlot; slot <= endSlot; slot++ {
			slots = append(slots, slot)
		}
		return slots, nil
	}
	for _, slot := range i.blocks {
		if slot >= startSlot && slot <= endSlot {
			slots = append(slots, slot)
		}
	}
	return slots, nil
}

// fakeLatestBlockStore is a hand-written test double for
// store.LatestBlockStore.
type fakeLatestBlockStore struct {
	mu         sync.Mutex
	latestSlot uint64
	latestErr  error
	advanceErr error
	advanced   []uint64
	advanceCtx context.Context
}

func (s *fakeLatestBlockStore) Save(context.Context, event.Event) error { return nil }

// Advance records slot and, like the real store, never lowers latestSlot.
func (s *fakeLatestBlockStore) Advance(ctx context.Context, _ uuid.UUID, slot uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.advanceCtx = ctx
	if s.advanceErr != nil {
		return s.advanceErr
	}
	s.advanced = append(s.advanced, slot)
	s.latestSlot = max(s.latestSlot, slot)
	return nil
}

func (s *fakeLatestBlockStore) advancedSlots() []uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]uint64(nil), s.advanced...)
}

func (s *fakeLatestBlockStore) Supports(store.Type, reflect.Type) bool { return true }

func (s *fakeLatestBlockStore) Get(context.Context, uuid.UUID) (uint64, time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.latestErr != nil {
		return 0, time.Now(), s.latestErr
	}
	return s.latestSlot, time.Now(), nil
}

var _ appstore.LatestBlockStore = (*fakeLatestBlockStore)(nil)

// --- tests ---

func TestSolanaStartSlotCalculator_GetStartSlot_NoStoredSlot_UsesInteractorSlot(t *testing.T) {
	store := &fakeLatestBlockStore{}

	n := &node.Node{ID: uuid.New()}
	c := NewSolanaStartSlotCalculator(n, &fakeBlockInteractor{slot: 123}, store)

	slot, err := c.GetStartSlot(context.Background())

	require.NoError(t, err)
	assert.Equal(t, uint64(123), slot)
}

func TestSolanaStartSlotCalculator_GetStartSlot_NoStoredSlot_UsesInitialCursor(t *testing.T) {
	store := &fakeLatestBlockStore{}

	n := &node.Node{ID: uuid.New(), Subscription: node.SubscriptionConfiguration{InitialCursor: 5}}
	c := NewSolanaStartSlotCalculator(n, &fakeBlockInteractor{slot: 123}, store)

	slot, err := c.GetStartSlot(context.Background())

	require.NoError(t, err)
	assert.Equal(t, uint64(5), slot)
}

func TestSolanaStartSlotCalculator_GetStartSlot_StoredSlot_ReturnsStoredSlot(t *testing.T) {
	store := &fakeLatestBlockStore{latestSlot: 99}

	n := &node.Node{ID: uuid.New()}
	c := NewSolanaStartSlotCalculator(n, &fakeBlockInteractor{}, store)

	slot, err := c.GetStartSlot(context.Background())

	require.NoError(t, err)
	assert.Equal(t, uint64(99), slot)
}

func TestSolanaStartSlotCalculator_GetStartSlot_StoreError_ReturnsError(t *testing.T) {
	dbErr := errors.New("connection reset")
	store := &fakeLatestBlockStore{latestErr: dbErr}

	n := &node.Node{ID: uuid.New()}
	c := NewSolanaStartSlotCalculator(n, &fakeBlockInteractor{}, store)

	slot, err := c.GetStartSlot(context.Background())

	assert.ErrorIs(t, err, dbErr)
	assert.Equal(t, uint64(0), slot)
}

func TestSolanaStartSlotCalculator_GetStartSlot_InteractorError_ReturnsError(t *testing.T) {
	store := &fakeLatestBlockStore{}
	interactorErr := errors.New("rpc failed")

	n := &node.Node{ID: uuid.New()}
	c := NewSolanaStartSlotCalculator(n, &fakeBlockInteractor{slotErr: interactorErr}, store)

	slot, err := c.GetStartSlot(context.Background())

	assert.ErrorIs(t, err, interactorErr)
	assert.Equal(t, uint64(0), slot)
}

func TestSolanaStartSlotCalculator_LatestSlot_StoredSlot_ReturnsIt(t *testing.T) {
	store := &fakeLatestBlockStore{latestSlot: 99}

	n := &node.Node{ID: uuid.New()}
	c := NewSolanaStartSlotCalculator(n, nil, store)

	slot, err := c.LatestSlot(context.Background())

	require.NoError(t, err)
	assert.Equal(t, uint64(99), slot)
}

func TestSolanaStartSlotCalculator_LatestSlot_NoStoredSlot_ReturnsZeroWithoutInteractor(t *testing.T) {
	n := &node.Node{ID: uuid.New()}
	c := NewSolanaStartSlotCalculator(n, nil, &fakeLatestBlockStore{})

	slot, err := c.LatestSlot(context.Background())

	require.NoError(t, err)
	assert.Zero(t, slot, "the chain tip is GetStartSlot's fallback, not LatestSlot's")
}

func TestSolanaStartSlotCalculator_LatestSlot_StoreError_ReturnsError(t *testing.T) {
	dbErr := errors.New("connection reset")
	n := &node.Node{ID: uuid.New()}
	c := NewSolanaStartSlotCalculator(n, nil, &fakeLatestBlockStore{latestErr: dbErr})

	_, err := c.LatestSlot(context.Background())

	assert.ErrorIs(t, err, dbErr)
}

func TestSolanaStartSlotCalculator_GetStartSlot_GrpcNodeStoredSlot_ReturnsStoredSlot(t *testing.T) {
	n := newGrpcNodeWithBackfill(t)
	c := NewSolanaStartSlotCalculator(n, &fakeBlockInteractor{}, &fakeLatestBlockStore{latestSlot: 99})

	slot, err := c.GetStartSlot(context.Background())

	require.NoError(t, err)
	assert.Equal(t, uint64(99), slot, "a streamed slot may have been only partly processed")
}

func TestSolanaStartSlotCalculator_GetStartSlot_GrpcNodeNoStoredSlot_UsesInteractorSlot(t *testing.T) {
	n := newGrpcNodeWithBackfill(t)
	c := NewSolanaStartSlotCalculator(n, &fakeBlockInteractor{slot: 123}, &fakeLatestBlockStore{})

	slot, err := c.GetStartSlot(context.Background())

	require.NoError(t, err)
	assert.Equal(t, uint64(123), slot)
}
