package subscription

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	coreconfigurationmanager "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/configurationmanager"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/dispatch"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/error"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/interactor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/logging"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/retry"
	appstore "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/store"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/block"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/node"
)

// errSubscriptionChannelClosed is returned when the interactor closes the
// transaction or error channel of a subscription. Interactors must never close
// them, so this means a bug in the interactor and is not retried; besides, an
// interactor that reuses its channels across subscriptions would hand the same
// closed channels back on every resubscription.
var errSubscriptionChannelClosed = errors.New("subscription channel closed unexpectedly")

// SolanaGrpcTransactionSubscriber streams a GRPC node's transactions and
// dispatches them. A failed subscription is retried with the delays of
// retryConfiguration but with common.InfiniteRetries attempts, whatever its
// MaxRetries: a subscriber that runs out of retries stops for good, so it
// keeps retrying for as long as the node is down. A panic resubscribes (see
// Subscribe).
type SolanaGrpcTransactionSubscriber struct {
	n                   *node.Node
	interactor          interactor.TransactionInteractor
	dispatcher          dispatch.Dispatcher
	filterConfigManager coreconfigurationmanager.FilterConfigurationManager
	gapRecovery         *solanaGrpcGapRecovery
	checkpoint          *solanaGrpcSlotCheckpoint
	checkpointInterval  time.Duration
	retryer             retry.Retryer
	retryConfiguration  *common.RetryConfiguration
	maxAttempts         int
}

// NewSolanaGrpcTransactionSubscriber builds the subscriber of a GRPC node.
// startSlotCalculator gives the node's last processed slot, where gap recovery
// starts. backfillBlockInteractor reads the node's BackfillRpc; it is nil when
// the node has none, and then slots the gRPC server can't replay are lost.
func NewSolanaGrpcTransactionSubscriber(n *node.Node,
	interactor interactor.TransactionInteractor,
	dispatcher dispatch.Dispatcher,
	filterConfigManager coreconfigurationmanager.FilterConfigurationManager,
	startSlotCalculator *SolanaStartSlotCalculator,
	backfillBlockInteractor interactor.BlockInteractor,
	latestBlockStore appstore.LatestBlockStore,
	retryer retry.Retryer,
	retryConfiguration *common.RetryConfiguration,
) *SolanaGrpcTransactionSubscriber {
	// A zero interval would make the ticker panic.
	checkpointInterval := node.DefaultGrpcCheckpointInterval
	if grpc, ok := n.Subscription.MethodConfiguration.(node.GrpcTransactionSubscriptionMethodConfiguration); ok && grpc.CheckpointInterval > 0 {
		checkpointInterval = grpc.CheckpointInterval
	}
	return &SolanaGrpcTransactionSubscriber{
		n:                   n,
		interactor:          interactor,
		dispatcher:          dispatcher,
		filterConfigManager: filterConfigManager,
		gapRecovery:         newSolanaGrpcGapRecovery(n, interactor, backfillBlockInteractor, dispatcher, startSlotCalculator, retryer),
		checkpoint:          newSolanaGrpcSlotCheckpoint(n, latestBlockStore, checkpointInterval),
		checkpointInterval:  checkpointInterval,
		retryer:             retryer,
		retryConfiguration:  retryConfiguration,
		maxAttempts:         common.InfiniteRetries,
	}
}

// Subscribe runs the subscription in the background until ctx is done or the
// interactor closes its channels. A panic doesn't stop it: after the
// connection's MaxDelay the subscription is stopped, in case the stream was
// left open, and started again. The interactor is closed once it ends.
func (s *SolanaGrpcTransactionSubscriber) Subscribe(ctx context.Context) {
	go func() {
		defer s.closeInteractor(ctx)
		logging.InfoWithCtx(ctx, "Subscription starting", "node", s.n.Name)
		restart := false
		for s.runRecoveringPanic(ctx, restart) {
			select {
			case <-ctx.Done():
				return
			case <-time.After(s.retryConfiguration.MaxDelay):
			}
			logging.InfoWithCtx(ctx, "Subscription restarting after a panic", "node", s.n.Name)
			restart = true
		}
	}()
}

// runRecoveringPanic runs the subscription once and reports whether it ended
// in a panic. On a restart it first stops the subscription the panic may
// have left open; that call is covered by the same recovery.
func (s *SolanaGrpcTransactionSubscriber) runRecoveringPanic(ctx context.Context, restart bool) (panicked bool) {
	defer func() {
		if r := recover(); r != nil {
			s.logPanic(ctx, r)
			panicked = true
		}
	}()
	if restart {
		if err := s.interactor.Stop(); err != nil {
			logging.DebugWithCtx(ctx, "No subscription to stop after a panic", "node", s.n.Name, "error", err)
		}
	}
	s.handleTransactions(ctx)
	return false
}

// closeInteractor closes the interactor once the subscription has ended. A
// panic while closing is logged, so it can't bring the process down.
func (s *SolanaGrpcTransactionSubscriber) closeInteractor(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			s.logPanic(ctx, r)
		}
	}()
	s.interactor.Close()
}

func (s *SolanaGrpcTransactionSubscriber) handleTransactions(ctx context.Context) {
	_, err := s.retryer.Execute(ctx, retry.FromRetryConfiguration(s.retryConfiguration, []error{errSubscriptionChannelClosed}, logFailAttempt(s.n.Name), retry.WithMaxAttempts(s.maxAttempts)), func(ctx context.Context, attempt retry.Attempt) (any, error) {
		return nil, s.subscribe(ctx, attempt)
	})
	switch {
	case ctx.Err() != nil:
		logging.InfoWithCtx(ctx, "Subscription stopped", "node", s.n.Name)
	case errors.Is(err, errSubscriptionChannelClosed):
		logging.ErrorWithCtx(ctx, "Subscription stopped because the interactor closed its channels", "node", s.n.Name, "error", err)
	case err != nil:
		logging.ErrorWithCtx(ctx, "Subscription stopped due to error after retries", "node", s.n.Name, "error", err)
	}
}

// subscribe runs one subscription attempt: it recovers the slots missed since
// the last processed one, opens the stream and processes it until it ends.
func (s *SolanaGrpcTransactionSubscriber) subscribe(ctx context.Context, attempt retry.Attempt) error {
	filterAddresses, err := s.getAddressesFromFilters(ctx)
	if err != nil {
		return err
	}
	if len(filterAddresses) == 0 {
		logging.WarnWithCtx(ctx, "Subscription not started because there are no filters", "node", s.n.Name)
		return nil
	}
	start, err := s.gapRecovery.resolveStreamStart(ctx)
	if err != nil {
		return err
	}
	if start.filtersMayHaveChanged {
		if filterAddresses, err = s.getAddressesFromFilters(ctx); err != nil {
			return err
		}
	}
	updates, errChan, err := s.interactor.Subscribe(ctx, filterAddresses, start.fromSlot)
	if err != nil {
		return err
	}
	return s.processStream(ctx, attempt, updates, errChan)
}

// processStream processes the stream's updates until the context is canceled
// or the stream ends and returns the error that ended it. The slot checkpoint
// runs while the stream does and persists the reached slot once more when it
// ends.
func (s *SolanaGrpcTransactionSubscriber) processStream(
	ctx context.Context,
	attempt retry.Attempt,
	updates <-chan block.SolanaSubscriptionUpdate, errChan <-chan error,
) error {
	s.checkpoint.start()
	ticker := time.NewTicker(s.checkpointInterval)
	defer func() {
		ticker.Stop()
		s.checkpoint.flush(ctx)
	}()
	shouldResetAttempts := true
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			s.checkpoint.tick(ctx)
		case update, ok := <-updates:
			if !ok {
				// A closed channel has no buffer left to process. Without this check the
				// loop would spin forever receiving zero-value updates.
				return s.endSubscription(ctx, errSubscriptionChannelClosed)
			}
			if err := s.handleUpdate(ctx, update); err != nil {
				return s.endSubscription(ctx, err)
			}
			if shouldResetAttempts {
				attempt.Reset() // Reset attempts in case the subscription has been recovered after retries
				shouldResetAttempts = false
			}
		case err, ok := <-errChan:
			if !ok {
				// A closed error channel also ends the subscription; without this check the
				// loop would spin forever receiving nil errors.
				err = errSubscriptionChannelClosed
			}
			return s.processBufferAndEnd(ctx, updates, err)
		}
	}
}

// processBufferAndEnd processes the updates still buffered once the stream has
// reported streamErr, so no transaction is lost, and then ends the
// subscription.
func (s *SolanaGrpcTransactionSubscriber) processBufferAndEnd(ctx context.Context,
	updates <-chan block.SolanaSubscriptionUpdate, streamErr error,
) error {
	for {
		select {
		case update, ok := <-updates:
			if !ok {
				// The interactor is done with this subscription, so do not resubscribe,
				// but keep the error that ended it.
				if !errors.Is(streamErr, errSubscriptionChannelClosed) {
					streamErr = fmt.Errorf("%w: %w", errSubscriptionChannelClosed, streamErr)
				}
				return s.endSubscription(ctx, streamErr)
			}
			if err := s.handleUpdate(ctx, update); err != nil {
				return s.endSubscription(ctx, err)
			}
		default:
			return s.endSubscription(ctx, streamErr)
		}
	}
}

// endSubscription returns err to the retryer once the open stream has failed,
// either with a stream error or with an error processing one of its
// transactions. An ordinary error stops the subscription first, so the
// retryer can resubscribe; the interactor rejects a new subscription while
// the old one still exists. errSubscriptionChannelClosed is not retried, so
// stopping is left to Subscribe's deferred Close, which stops the
// subscription as well, and logging to handleTransactions, which logs it
// once the retryer returns it.
func (s *SolanaGrpcTransactionSubscriber) endSubscription(ctx context.Context, err error) error {
	if errors.Is(err, errSubscriptionChannelClosed) {
		return err
	}
	serr := s.interactor.Stop()
	logging.WarnWithCtx(ctx, "Error received in subscription, resubscribing...", "node", s.n.Name, "error", err, "stopError", serr)
	return err
}

func (s *SolanaGrpcTransactionSubscriber) handleUpdate(ctx context.Context, update block.SolanaSubscriptionUpdate) error {
	switch u := update.(type) {
	case block.SolanaSubscriptionTransaction:
		if s.checkpoint.passed(u.Slot) {
			// Out of order: the checkpoint's margin is what keeps it replayable
			logging.WarnWithCtx(ctx, "Transaction received after a later slot update",
				"node", s.n.Name, "slot", u.Slot, "signature", u.Transaction.Signature)
		}
		s.checkpoint.hold(u.Slot)
		if err := s.handleTransaction(ctx, u); err != nil {
			return err
		}
		s.checkpoint.release()
	case block.SolanaSubscriptionSlot:
		s.checkpoint.reach(u.Slot)
	}
	return nil
}

func (s *SolanaGrpcTransactionSubscriber) handleTransaction(ctx context.Context, sTx block.SolanaSubscriptionTransaction) error {
	solanaTx, err := event.NewSolanaTransaction(s.n.ID, sTx.Transaction.Signature, sTx.Slot, event.ToInstructionData(sTx.Transaction.Instructions), sTx.Transaction.Accounts, sTx.Transaction.Logs, sTx.Transaction.Err)
	if err != nil {
		// Do not return error for not stopping transaction processing when creating the SolanaTransaction, this should not happen if GRPC subscription returns proper fields
		logging.ErrorWithCtx(ctx, "error creating solana transaction", "node", s.n.Name, "error", err)
		return nil
	}

	return s.dispatcher.Dispatch(ctx, solanaTx.ToSolanaRawTransactionEvent())
}

func (s *SolanaGrpcTransactionSubscriber) getAddressesFromFilters(ctx context.Context) ([]string, error) {
	filters, err := s.filterConfigManager.Load(ctx)
	if err != nil {
		return nil, err
	}
	addressesMap := make(map[string]struct{})
	for _, filter := range filters {
		if filter.NodeID() == s.n.ID {
			for _, address := range filter.Addresses() {
				addressesMap[address] = struct{}{}
			}
		}
	}
	return slices.Collect(maps.Keys(addressesMap)), nil
}

// logPanic logs a recovered panic r with its stack trace. It must be called
// from the deferred function that recovered it, so the stack is the panic's.
func (s *SolanaGrpcTransactionSubscriber) logPanic(ctx context.Context, r any) {
	info := panicinfo.NewPanicInfo(r)
	logging.ErrorWithCtx(ctx,
		fmt.Sprintf("%s %s", panicinfo.PANIC_RECOVERED_TAG, "Subscription panic recovered"),
		"node", s.n.Name,
		"panic", info.Message,
		"file", info.File,
		"line", info.Line,
		"trace", info.FormatStackTrace(),
	)
}
