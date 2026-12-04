package trigger

import (
	"context"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/store"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
)

type LatestBlockStorePermanentTrigger struct {
	latestBlockStore store.LatestBlockStore
}

func NewLatestBlockStorePermanentTrigger(
	latestBlockStore store.LatestBlockStore,
) *LatestBlockStorePermanentTrigger {
	return &LatestBlockStorePermanentTrigger{
		latestBlockStore: latestBlockStore,
	}
}

// Process saves a block event's slot as the node's latest slot. A GRPC node's
// raw transaction events are not saved: its slot checkpoint is the only writer
// of its latest slot.
func (t *LatestBlockStorePermanentTrigger) Process(ctx context.Context, e event.Event) error {
	switch e.(type) {
	case event.SolanaBlockEvent:
		sb := e.(event.SolanaBlockEvent)
		return t.latestBlockStore.Advance(ctx, sb.NodeID(), sb.Slot())
	default:
		return nil
	}
}

func (t *LatestBlockStorePermanentTrigger) Supports(e event.Event) bool {
	switch e.(type) {
	case event.BlockEvent:
		return true
	default:
		return false
	}
}

var _ PermanentTrigger = (*LatestBlockStorePermanentTrigger)(nil)
