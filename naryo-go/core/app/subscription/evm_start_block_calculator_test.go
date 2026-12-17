//go:build test

package subscription

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/node"
)

// newEvmNode builds a valid EVM POLL node whose subscription starts at
// initialCursor.
func newEvmNode(t *testing.T, initialCursor uint64) *node.Node {
	t.Helper()
	endpoint, err := common.NewConnectionEndpointFromURL("http://localhost:8545")
	require.NoError(t, err)
	connection, err := common.NewHttpConnection(endpoint, common.DefaultRetryConfiguration(), nil)
	require.NoError(t, err)
	method, err := node.NewPollBlockSubscriptionMethodConfiguration(time.Second, 0)
	require.NoError(t, err)
	subscription, err := node.NewSubscriptionConfiguration(method, initialCursor, false)
	require.NoError(t, err)
	n, err := node.NewEvmNode(uuid.New(), "evm-node", connection, subscription, "", nil, nil)
	require.NoError(t, err)
	return n
}

func TestEvmStartBlockCalculator_GetStartBlock_StoredBlock_ReturnsItWithoutInteractor(t *testing.T) {
	// A nil interactor proves the node isn't asked for its current block
	c := NewEvmStartBlockCalculator(newEvmNode(t, 10), nil, &fakeLatestBlockStore{latestSlot: 99})

	block, err := c.GetStartBlock(context.Background())

	require.NoError(t, err)
	assert.Equal(t, uint64(99), block)
}

func TestEvmStartBlockCalculator_GetStartBlock_NothingStored(t *testing.T) {
	tests := map[string]struct {
		initialCursor uint64
		want          uint64
	}{
		"InitialCursorSet": {initialCursor: 1234, want: 1234},
		// 0 means no initial cursor is configured: the node starts at its current block
		"InitialCursorZero": {initialCursor: 0, want: 500},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			c := NewEvmStartBlockCalculator(newEvmNode(t, tc.initialCursor), &fakeBlockInteractor{slot: 500}, &fakeLatestBlockStore{})

			block, err := c.GetStartBlock(context.Background())

			require.NoError(t, err)
			assert.Equal(t, tc.want, block)
		})
	}
}

func TestEvmStartBlockCalculator_GetStartBlock_InitialCursorSet_DoesNotUseInteractor(t *testing.T) {
	// A nil interactor proves the node isn't asked for its current block
	c := NewEvmStartBlockCalculator(newEvmNode(t, 1234), nil, &fakeLatestBlockStore{})

	block, err := c.GetStartBlock(context.Background())

	require.NoError(t, err)
	assert.Equal(t, uint64(1234), block)
}

func TestEvmStartBlockCalculator_GetStartBlock_StoreError_ReturnsError(t *testing.T) {
	dbErr := errors.New("db down")
	c := NewEvmStartBlockCalculator(newEvmNode(t, 0), &fakeBlockInteractor{slot: 500}, &fakeLatestBlockStore{latestErr: dbErr})

	_, err := c.GetStartBlock(context.Background())

	require.ErrorIs(t, err, dbErr)
}

func TestEvmStartBlockCalculator_GetStartBlock_InteractorError_ReturnsError(t *testing.T) {
	rpcErr := errors.New("rpc down")
	c := NewEvmStartBlockCalculator(newEvmNode(t, 0), &fakeBlockInteractor{slotErr: rpcErr}, &fakeLatestBlockStore{})

	_, err := c.GetStartBlock(context.Background())

	require.ErrorIs(t, err, rpcErr)
}

func TestEvmStartBlockCalculator_LatestBlock(t *testing.T) {
	dbErr := errors.New("db down")
	tests := map[string]struct {
		store   *fakeLatestBlockStore
		want    uint64
		wantErr error
	}{
		"StoredBlock":   {store: &fakeLatestBlockStore{latestSlot: 99}, want: 99},
		"NothingStored": {store: &fakeLatestBlockStore{}, want: 0},
		"StoreError":    {store: &fakeLatestBlockStore{latestErr: dbErr}, wantErr: dbErr},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			// A nil interactor proves LatestBlock never asks the node
			c := NewEvmStartBlockCalculator(newEvmNode(t, 0), nil, tc.store)

			block, err := c.LatestBlock(context.Background())

			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, block)
		})
	}
}
