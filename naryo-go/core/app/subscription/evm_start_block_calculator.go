package subscription

import (
	"context"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/node"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/interactor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/store"
)

// EvmStartBlockCalculator works out the block an EVM node starts ingesting
// from. It is EVM-only: Solana nodes, which work with slots, use
// SolanaStartSlotCalculator.
type EvmStartBlockCalculator struct {
	n                *node.Node
	blockInteractor  interactor.BlockInteractor
	latestBlockStore store.LatestBlockStore
}

// NewEvmStartBlockCalculator builds an EvmStartBlockCalculator for the node
// nodeID.
func NewEvmStartBlockCalculator(
	n *node.Node,
	blockInteractor interactor.BlockInteractor,
	latestBlockStore store.LatestBlockStore,
) *EvmStartBlockCalculator {
	return &EvmStartBlockCalculator{
		n:                n,
		blockInteractor:  blockInteractor,
		latestBlockStore: latestBlockStore,
	}
}

// LatestBlock returns the node's last processed block, or 0 when there is
// none.
func (c *EvmStartBlockCalculator) LatestBlock(ctx context.Context) (uint64, error) {
	block, _, err := c.latestBlockStore.Get(ctx, c.n.ID)
	return block, err
}

// GetStartBlock returns the first block to process: the node's last
// processed block, so a partly processed block is processed again (the
// dispatcher's idempotency check skips what was already done); otherwise
// the initial block when one is configured; otherwise the node's current
// block.
func (c *EvmStartBlockCalculator) GetStartBlock(ctx context.Context) (uint64, error) {
	latestBlock, err := c.LatestBlock(ctx)
	if err != nil {
		return 0, err
	}
	if latestBlock == 0 {
		if c.n.Subscription.InitialCursor == 0 {
			return c.blockInteractor.GetCurrentBlockNumber(ctx) // Latest block in evm network
		}
		return c.n.Subscription.InitialCursor, nil
	}
	return latestBlock, nil
}
