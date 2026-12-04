package subscription

import (
	"context"
	"time"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/logging"
	appstore "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/store"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/node"
)

// flushTimeout bounds the persist when a stream ends, which may happen while
// the process shuts down.
const flushTimeout = 5 * time.Second

// streamOrderMargin is how many slots behind the reached slot the checkpoint
// persists. A provider can send a slot update before an earlier slot's
// transaction (seen on Helius when a replay starts near the tip), so the
// reached slot alone could pass a transaction not yet delivered.
const streamOrderMargin uint64 = 31

// solanaGrpcSlotCheckpoint persists the last slot a GRPC stream has reached,
// less streamOrderMargin and the commitment's fork margin, as the node's
// latest slot. It is the only writer of a GRPC node's latest slot. While a
// transaction is being dispatched its slot is held, so a dispatch that fails
// (or panics) leaves the latest slot before it and the next stream replays it.
//
// It is used only from the subscription goroutine, so it holds no lock.
type solanaGrpcSlotCheckpoint struct {
	n                *node.Node
	latestBlockStore appstore.LatestBlockStore
	timeout          time.Duration
	reached          *uint64
	persisted        *uint64
	held             *uint64
}

func newSolanaGrpcSlotCheckpoint(
	n *node.Node,
	latestBlockStore appstore.LatestBlockStore,
	timeout time.Duration,
) *solanaGrpcSlotCheckpoint {
	return &solanaGrpcSlotCheckpoint{
		n:                n,
		latestBlockStore: latestBlockStore,
		timeout:          timeout,
	}
}

func (c *solanaGrpcSlotCheckpoint) start() {
	c.reached = nil
	c.persisted = nil
	c.held = nil
}

func (c *solanaGrpcSlotCheckpoint) reach(slot uint64) {
	if c.reached == nil || slot > *c.reached {
		c.reached = &slot
	}
}

// hold keeps the persisted slot before slot until release.
func (c *solanaGrpcSlotCheckpoint) hold(slot uint64) {
	c.held = &slot
}

func (c *solanaGrpcSlotCheckpoint) release() {
	c.held = nil
}

// passed reports whether the stream has already reached a slot after slot.
func (c *solanaGrpcSlotCheckpoint) passed(slot uint64) bool {
	return c.reached != nil && slot < *c.reached
}

// tick persists the reached slot. Errors are only logged: a failed checkpoint
// must not end the stream.
func (c *solanaGrpcSlotCheckpoint) tick(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	c.persist(ctx)
}

// flush persists the reached slot once the stream has ended, even when ctx is
// already cancelled by a shutdown.
func (c *solanaGrpcSlotCheckpoint) flush(ctx context.Context) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), flushTimeout)
	defer cancel()
	c.persist(ctx)
}

func (c *solanaGrpcSlotCheckpoint) persist(ctx context.Context) {
	margin := streamOrderMargin + c.n.Commitment.SolanaForkMargin()
	if c.reached == nil || *c.reached < margin {
		return
	}
	slot := *c.reached - margin
	if c.held != nil {
		if *c.held == 0 {
			return
		}
		slot = min(slot, *c.held-1)
	}
	if c.persisted != nil && *c.persisted == slot {
		return
	}
	if err := c.latestBlockStore.Advance(ctx, c.n.ID, slot); err != nil {
		logging.WarnWithCtx(ctx, "Slot checkpoint could not advance the latest slot", "node", c.n.Name, "slot", slot, "error", err)
		return
	}
	c.persisted = &slot
	logging.DebugWithCtx(ctx, "Slot checkpoint advanced the latest slot", "node", c.n.Name, "slot", slot)
}
