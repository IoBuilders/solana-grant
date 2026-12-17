package subscription

import (
	"context"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/interactor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/store"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/node"
)

type SolanaStartSlotCalculator struct {
	n                *node.Node
	blockInteractor  interactor.BlockInteractor
	latestBlockStore store.LatestBlockStore
}

func NewSolanaStartSlotCalculator(n *node.Node, blockInteractor interactor.BlockInteractor, latestBlockStore store.LatestBlockStore) *SolanaStartSlotCalculator {
	return &SolanaStartSlotCalculator{
		n:                n,
		blockInteractor:  blockInteractor,
		latestBlockStore: latestBlockStore,
	}
}

// LatestSlot returns the node's last processed slot, or 0 when there is none.
func (c *SolanaStartSlotCalculator) LatestSlot(ctx context.Context) (uint64, error) {
	slot, _, err := c.latestBlockStore.Get(ctx, c.n.ID)
	return slot, err
}

// GetStartSlot returns the first slot to process: the network's current slot or initial cursor
// when there is no last processed slot. Both GRPC and RPC subscriptions start at the persisted slot
// so partial processed slots are reprocessed with idempotency check in dispatcher.
func (c *SolanaStartSlotCalculator) GetStartSlot(ctx context.Context) (uint64, error) {
	latestSlot, err := c.LatestSlot(ctx)
	if err != nil {
		return 0, err
	}
	if latestSlot == 0 {
		if c.n.Subscription.InitialCursor == 0 {
			return c.blockInteractor.GetCurrentBlockNumber(ctx) // Latest slot in solana network
		}
		return c.n.Subscription.InitialCursor, nil
	}
	return latestSlot, nil
}
