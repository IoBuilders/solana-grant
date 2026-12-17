package subscription

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/dispatch"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/error"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/interactor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/logging"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/retry"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/node"
)

// SolanaPollSlotSubscriber polls a node for the slots that have a block and
// dispatches a SlotEvent for each. A failed iteration is retried with the
// delays of retryConfiguration but with common.InfiniteRetries attempts,
// whatever its MaxRetries: a subscriber that runs out of retries stops for
// good, so it keeps retrying for as long as the node is down. A panic
// restarts the subscription from the slot it was on (see Subscribe).
type SolanaPollSlotSubscriber struct {
	slot                uint64
	n                   *node.Node
	blockInteractor     interactor.BlockInteractor
	dispatcher          dispatch.Dispatcher
	startSlotCalculator *SolanaStartSlotCalculator
	retryer             retry.Retryer
	retryConfiguration  *common.RetryConfiguration
	maxAttempts         int
}

func NewSolanaPollSlotSubscriber(n *node.Node,
	blockInteractor interactor.BlockInteractor,
	dispatcher dispatch.Dispatcher,
	startSlotCalculator *SolanaStartSlotCalculator,
	retryer retry.Retryer,
	retryConfiguration *common.RetryConfiguration,
) *SolanaPollSlotSubscriber {
	return &SolanaPollSlotSubscriber{
		slot:                0,
		n:                   n,
		blockInteractor:     blockInteractor,
		dispatcher:          dispatcher,
		startSlotCalculator: startSlotCalculator,
		retryer:             retryer,
		retryConfiguration:  retryConfiguration,
		maxAttempts:         common.InfiniteRetries,
	}
}

// Subscribe runs the subscription in the background until ctx is done. A
// panic doesn't stop it: the subscription restarts from the slot it was on
// after the connection's MaxDelay.
func (s *SolanaPollSlotSubscriber) Subscribe(ctx context.Context) {
	go func() {
		logging.InfoWithCtx(ctx, "Subscription starting", "node", s.n.Name)
		s.runRestartingOnPanic(ctx)
	}()
}

// runRestartingOnPanic runs the subscription until it ends without a panic,
// restarting it after the connection's MaxDelay whenever it panics.
func (s *SolanaPollSlotSubscriber) runRestartingOnPanic(ctx context.Context) {
	for {
		var panicked panicinfo.PanicInfo
		if err := s.run(ctx); !errors.As(err, &panicked) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(s.retryConfiguration.MaxDelay):
		}
		logging.InfoWithCtx(ctx, "Subscription restarting after a panic", "node", s.n.Name, "slot", s.slot)
	}
}

func (s *SolanaPollSlotSubscriber) Run(ctx context.Context) (err error) {
	if s.n.Subscription.FinalSlot == nil {
		return fmt.Errorf("cannot run subscription synchronously because FinalSlot is not defined")
	}
	logging.InfoWithCtx(ctx, "Backfill subscription starting", "node", s.n.Name)
	return s.run(ctx)
}

func (s *SolanaPollSlotSubscriber) run(ctx context.Context) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = s.handlePanic(ctx, r)
		}
	}()
	return s.handleSlots(ctx)
}

func (s *SolanaPollSlotSubscriber) handleSlots(ctx context.Context) error {
	for {
		if s.reachedFinalSlot() {
			logging.InfoWithCtx(ctx, "Backfill subscription reached final slot", "node", s.n.Name, "final slot", *s.n.Subscription.FinalSlot)
			return nil
		}
		select {
		case <-ctx.Done():
			logging.InfoWithCtx(ctx, "Subscription stopped", "node", s.n.Name)
			return ctx.Err()
		default:
			_, err := s.retryer.Execute(ctx, retry.FromRetryConfiguration(s.retryConfiguration, nil, logFailAttempt(s.n.Name), retry.WithMaxAttempts(s.maxAttempts)), func(ctx context.Context, _ retry.Attempt) (any, error) {
				if s.slot == 0 {
					// First iteration, get starting point
					slot, err := s.startSlotCalculator.GetStartSlot(ctx)
					if err != nil {
						return nil, err
					}
					s.slot = slot
					if s.reachedFinalSlot() {
						// Start slot already past the final slot, nothing to backfill
						return nil, nil
					}
				}
				// Check if slot is available, if not, wait polling time
				currentSlot, err := s.blockInteractor.GetCurrentBlockNumber(ctx)
				if err != nil {
					return nil, err
				}
				if s.slot > currentSlot {
					select {
					case <-ctx.Done():
					case <-time.After(s.n.Subscription.MethodConfiguration.(node.PollBlockSubscriptionMethodConfiguration).Interval):
					}
					return nil, nil
				}
				return nil, s.dispatchBlockSlots(ctx, s.endSlot(currentSlot))
			})
			if err != nil {
				logging.ErrorWithCtx(ctx,
					"Subscription stopped due to error after retries",
					"error", err,
					"slot", s.slot,
				)
				return err
			}
		}
	}
}

// endSlot returns the last slot to process in the current iteration:
// currentSlot, capped so the range [s.slot, end] spans at most the poll
// configuration's MaxSlotRange slots, and just before FinalSlot when it is
// set, since FinalSlot itself is never processed. A node further behind than
// MaxSlotRange catches up over several iterations, each one listing and
// dispatching a single range. Callers only call it once s.slot is at or
// behind currentSlot and before FinalSlot, so the result is never before
// s.slot.
func (s *SolanaPollSlotSubscriber) endSlot(currentSlot uint64) uint64 {
	end := currentSlot
	maxSlotRange := s.n.Subscription.MethodConfiguration.(node.PollBlockSubscriptionMethodConfiguration).MaxSlotRange
	if end-s.slot >= maxSlotRange {
		end = s.slot + maxSlotRange - 1
	}
	if s.n.Subscription.FinalSlot != nil && end >= *s.n.Subscription.FinalSlot {
		end = *s.n.Subscription.FinalSlot - 1
	}
	return end
}

// dispatchBlockSlots lists the slots in [s.slot, end] that have a block and
// dispatches a SlotEvent for each one, in order, so skipped slots never
// reach the slot processor. s.slot advances past every dispatched slot, and
// past end once all of them are dispatched. If listing fails, nothing is
// dispatched and s.slot is left unchanged; if ctx is done mid-range, s.slot
// is left at the first slot not yet dispatched.
func (s *SolanaPollSlotSubscriber) dispatchBlockSlots(ctx context.Context, end uint64) error {
	slots, err := s.blockInteractor.GetBlocks(ctx, s.slot, end)
	if err != nil {
		return err
	}
	logging.DebugWithCtx(ctx, fmt.Sprintf("Processing slots %d-%d", s.slot, end), "node", s.n.Name, "blocks", len(slots))
	for _, slot := range slots {
		if ctx.Err() != nil {
			return nil
		}
		logging.DebugWithCtx(ctx, fmt.Sprintf("Processing slot: %d", slot), "node", s.n.Name)
		slotEvent, _ := event.NewSlotEvent(s.n.ID, slot, time.Now())
		if err := s.dispatcher.Dispatch(ctx, slotEvent); err != nil {
			return err
		}
		s.slot = slot + 1
	}
	s.slot = end + 1
	return nil
}

func (s *SolanaPollSlotSubscriber) reachedFinalSlot() bool {
	// FinalSlot is not processed as it is the first block that should be processed in GRPC subscription
	return s.n.Subscription.FinalSlot != nil && s.slot >= *s.n.Subscription.FinalSlot
}

func (s *SolanaPollSlotSubscriber) handlePanic(ctx context.Context, r any) error {
	info := panicinfo.NewPanicInfo(r)
	logging.ErrorWithCtx(ctx,
		fmt.Sprintf("%s %s", panicinfo.PANIC_RECOVERED_TAG, "Subscription panic recovered"),
		"slot", s.slot,
		"node", s.n.Name,
		"panic", info.Message,
		"file", info.File,
		"line", info.Line,
		"trace", info.FormatStackTrace(),
	)
	return fmt.Errorf("subscription panic: %w", info)
}
