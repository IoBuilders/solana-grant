package subscription

import (
	"context"
	"fmt"
	"math"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/dispatch"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/interactor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/logging"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/retry"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/node"
)

// streamStart is where the gRPC stream starts once the gap is recovered.
type streamStart struct {
	// fromSlot is the slot the stream replays from, nil to start live.
	fromSlot *uint64
	// filtersMayHaveChanged reports that a backfill ran, which may have created
	// filters (dynamic filters).
	filtersMayHaveChanged bool
}

// solanaGrpcGapRecovery recovers the slots a GRPC node missed since its last
// processed slot (L): the gRPC server replays those still in its replay window,
// starting at F, and the node's backfill RPC reads the older ones. Without a
// replay window nothing is recovered.
type solanaGrpcGapRecovery struct {
	n                       *node.Node
	interactor              interactor.TransactionInteractor
	backfillBlockInteractor interactor.BlockInteractor
	dispatcher              dispatch.Dispatcher
	startSlotCalculator     *SolanaStartSlotCalculator
	retryer                 retry.Retryer
}

func newSolanaGrpcGapRecovery(
	n *node.Node,
	interactor interactor.TransactionInteractor,
	backfillBlockInteractor interactor.BlockInteractor,
	dispatcher dispatch.Dispatcher,
	startSlotCalculator *SolanaStartSlotCalculator,
	retryer retry.Retryer,
) *solanaGrpcGapRecovery {
	return &solanaGrpcGapRecovery{
		n:                       n,
		interactor:              interactor,
		backfillBlockInteractor: backfillBlockInteractor,
		dispatcher:              dispatcher,
		startSlotCalculator:     startSlotCalculator,
		retryer:                 retryer,
	}
}

// resolveStreamStart backfills what the stream can't replay and returns where
// the stream starts. A new check follows each backfill, as the replay
// window keeps moving while it runs.
func (r *solanaGrpcGapRecovery) resolveStreamStart(ctx context.Context) (streamStart, error) {
	var backfilledUntil uint64
	for {
		latestSlot, err := r.latestProcessedSlot(ctx, backfilledUntil)
		if err != nil {
			return streamStart{}, err
		}
		startSlot := latestSlot
		if latestSlot == 0 {
			if r.n.Subscription.InitialCursor == 0 {
				logging.InfoWithCtx(ctx, "No persisted slot or initial cursor configuration, subscribing from the current slot", "node", r.n.Name)
				return streamStart{filtersMayHaveChanged: backfilledUntil > 0}, nil
			}
			startSlot = r.n.Subscription.InitialCursor
		}
		first, err := firstAvailableSlot(ctx, r.interactor)
		if err != nil {
			return streamStart{}, err
		}

		if first == nil {
			logging.WarnWithCtx(ctx, "GRPC server has no replay window, slots after the start slot are not recovered",
				"node", r.n.Name, "startSlot", startSlot)
			return streamStart{filtersMayHaveChanged: backfilledUntil > 0}, nil
		}

		start, until := r.planWithReplayWindow(ctx, startSlot, *first)
		if start != nil {
			start.filtersMayHaveChanged = backfilledUntil > 0
			return *start, nil
		}

		if err := r.backfillBefore(ctx, until); err != nil {
			return streamStart{}, err
		}
		backfilledUntil = until
	}
}

// latestProcessedSlot returns L. A completed backfill counts as processing up
// to its last slot even when the last slots were skipped and so persisted no
// block; otherwise the same slots would be backfilled again and again.
func (r *solanaGrpcGapRecovery) latestProcessedSlot(ctx context.Context, backfilledUntil uint64) (uint64, error) {
	persistedSlot, err := r.startSlotCalculator.LatestSlot(ctx)
	if err != nil {
		return 0, err
	}
	return max(persistedSlot, backfilledUntil), nil
}

// planWithReplayWindow returns where the stream starts, or the slot to
// backfill to before checking again:
//   - S >= F: replay from S. S itself is replayed because gRPC may
//     have processed it only partly;
//   - S < F: backfill up to F-1. Without a backfill RPC those slots are lost
//     and the replay starts at F.
func (r *solanaGrpcGapRecovery) planWithReplayWindow(ctx context.Context, startSlot, firstAvailableSlot uint64) (start *streamStart, until uint64) {
	if startSlot >= firstAvailableSlot {
		logging.InfoWithCtx(ctx, "Replaying GRPC subscription", "node", r.n.Name,
			"firstAvailableSlot", firstAvailableSlot, "fromSlot", startSlot)
		return &streamStart{fromSlot: &startSlot}, 0
	}
	if !r.canBackfill() {
		logging.WarnWithCtx(ctx, "Slots outside the GRPC replay window are lost because the node has no backfill RPC",
			"node", r.n.Name, "fromSlot", startSlot, "toSlot", firstAvailableSlot-1, "lostSlots", firstAvailableSlot-startSlot)
		return &streamStart{fromSlot: &firstAvailableSlot}, 0
	}
	logging.InfoWithCtx(ctx, "Backfilling slots outside the GRPC replay window",
		"node", r.n.Name, "startSlot", startSlot, "toSlot", firstAvailableSlot-1)
	return nil, firstAvailableSlot
}

func (r *solanaGrpcGapRecovery) canBackfill() bool {
	return r.n.BackfillRpc != nil && r.backfillBlockInteractor != nil
}

// backfillBefore processes over the node's backfill RPC the slots from the
// start slot calculator's start slot up to slot (excluded), and returns once
// they are all processed.
func (r *solanaGrpcGapRecovery) backfillBefore(ctx context.Context, slot uint64) error {
	backfillNode, err := node.NewSolanaNode(r.n.ID, r.n.Name, r.n.BackfillRpc.Connection, r.n.BackfillRpc.Subscription, r.n.Commitment, nil, r.n.EventStore, r.n.Janitor)
	if err != nil {
		return fmt.Errorf("backfill failed: %w", err)
	}
	backfillNode.Subscription.FinalSlot = &slot
	backfill := NewSolanaPollSlotSubscriber(backfillNode, r.backfillBlockInteractor, r.dispatcher, r.startSlotCalculator, r.retryer, backfillNode.Connection.RetryConfiguration())
	if err := backfill.Run(ctx); err != nil {
		return fmt.Errorf("backfill failed: %w", err)
	}
	return nil
}

// firstAvailableSlot returns F, or nil without a replay window. Yellowstone
// reports math.MaxUint64 while its window is still empty.
func firstAvailableSlot(ctx context.Context, i interactor.TransactionInteractor) (*uint64, error) {
	slot, err := i.GetFirstAvailableSlot(ctx)
	if err != nil || slot == nil || *slot == math.MaxUint64 {
		return nil, err
	}
	return slot, nil
}
