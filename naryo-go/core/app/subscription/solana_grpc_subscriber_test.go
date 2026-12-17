//go:build test

package subscription

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/configurationmanager"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/dispatch"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/interactor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/logging"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/retry"
	appstore "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/store"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/block"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	domainfilter "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/node"
)

// grpcWaitTimeout bounds every wait on the subscriber goroutine. It is longer
// than the 1s minimum retry delay CustomRetryer enforces between attempts.
const grpcWaitTimeout = 5 * time.Second

// --- stubs ---

// subscription is what one Subscribe call of fakeTransactionInteractor
// returns. Tests close its channels only to cover an interactor doing so.
type subscription struct {
	txs  chan block.SolanaSubscriptionUpdate
	errs chan error
	err  error
}

func newSubscription(buffer int) subscription {
	return subscription{
		txs:  make(chan block.SolanaSubscriptionUpdate, buffer),
		errs: make(chan error, 1),
	}
}

// fakeTransactionInteractor is a hand-written test double for
// interactor.TransactionInteractor. Each Subscribe call returns the next
// scripted subscription (the last one is reused once the script runs out).
// onStop, if set, runs synchronously inside Stop.
type fakeTransactionInteractor struct {
	mu            sync.Mutex
	subscriptions []subscription
	addresses     [][]string
	slots         []*uint64
	stops         int
	onStop        func()
	panicOnGet    bool
	closeOnce     sync.Once
	closed        chan struct{}
	// firstAvailable scripts what successive GetFirstAvailableSlot calls return
	// (the last one is reused once the script runs out; nil when empty).
	firstAvailable      []*uint64
	firstAvailableErr   error
	firstAvailableCalls int
	firstAvailableCtxs  []context.Context
}

func newFakeTransactionInteractor(subscriptions ...subscription) *fakeTransactionInteractor {
	return &fakeTransactionInteractor{subscriptions: subscriptions, closed: make(chan struct{})}
}

func (f *fakeTransactionInteractor) Type() interactor.Type { return interactor.TypeTransaction }

func (f *fakeTransactionInteractor) Subscribe(_ context.Context, addresses []string, slot *uint64) (<-chan block.SolanaSubscriptionUpdate, <-chan error, error) {
	if f.panicOnGet {
		panic("interactor exploded")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.addresses = append(f.addresses, addresses)
	f.slots = append(f.slots, slot)
	i := min(len(f.addresses), len(f.subscriptions)) - 1
	sub := f.subscriptions[i]
	if sub.err != nil {
		return nil, nil, sub.err
	}
	return sub.txs, sub.errs, nil
}

func (f *fakeTransactionInteractor) UpdateTransactionsAddresses(context.Context, []string) error {
	return nil
}

func (f *fakeTransactionInteractor) GetFirstAvailableSlot(ctx context.Context) (*uint64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.firstAvailableCalls++
	f.firstAvailableCtxs = append(f.firstAvailableCtxs, ctx)
	if f.firstAvailableErr != nil {
		return nil, f.firstAvailableErr
	}
	if len(f.firstAvailable) == 0 {
		return nil, nil
	}
	i := min(f.firstAvailableCalls, len(f.firstAvailable)) - 1
	return f.firstAvailable[i], nil
}

func (f *fakeTransactionInteractor) Stop() error {
	f.mu.Lock()
	f.stops++
	cb := f.onStop
	f.mu.Unlock()
	if cb != nil {
		cb()
	}
	return nil
}

func (f *fakeTransactionInteractor) Close() {
	f.closeOnce.Do(func() { close(f.closed) })
}

func (f *fakeTransactionInteractor) getCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.addresses)
}

func (f *fakeTransactionInteractor) stopCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stops
}

// waitClosed waits for Close, which Subscribe's goroutine calls on its way out.
func (f *fakeTransactionInteractor) waitClosed(t *testing.T) {
	t.Helper()
	select {
	case <-f.closed:
	case <-time.After(grpcWaitTimeout):
		t.Fatal("subscription goroutine did not finish (interactor never closed)")
	}
}

// fakeFilter is a hand-written test double for domainfilter.Filter.
type fakeFilter struct {
	nodeID    uuid.UUID
	addresses []string
}

func (f fakeFilter) Addresses() []string           { return f.addresses }
func (f fakeFilter) ID() uuid.UUID                 { return uuid.Nil }
func (f fakeFilter) Name() domainfilter.Name       { return "" }
func (f fakeFilter) NodeID() uuid.UUID             { return f.nodeID }
func (f fakeFilter) Type() domainfilter.FilterType { return domainfilter.FilterTypeTransaction }

// fakeFilterConfigurationManager is a hand-written test double for
// configurationmanager.FilterConfigurationManager.
type fakeFilterConfigurationManager struct {
	mu      sync.Mutex
	filters []domainfilter.Filter
	err     error
	loads   int
}

func (m *fakeFilterConfigurationManager) Load(context.Context) ([]domainfilter.Filter, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.loads++
	return m.filters, m.err
}

func (m *fakeFilterConfigurationManager) loadCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.loads
}

// retryConfiguration allows maxRetries attempts with the shortest delay
// CustomRetryer accepts (1s) between them.
func retryConfiguration(maxRetries int) *common.RetryConfiguration {
	return &common.RetryConfiguration{
		MaxRetries:   maxRetries,
		InitialDelay: time.Second,
		MaxDelay:     time.Second,
		Multiplier:   1,
	}
}

func subscriptionTx(slot uint64, signature string) block.SolanaSubscriptionTransaction {
	return block.SolanaSubscriptionTransaction{
		Slot: slot,
		Transaction: block.SolanaTransaction{
			Signature:    signature,
			Accounts:     []string{"acc1", "prog1"},
			Instructions: []block.Instruction{{ProgramID: "prog1", Data: []byte{1}, Accounts: []string{"acc1"}}},
			Logs:         []string{"Program log: ok"},
		},
	}
}

func dispatchedSignatures(d *fakeDispatcher) []string {
	events := d.dispatched()
	sigs := make([]string, len(events))
	for i, e := range events {
		sigs[i] = e.(event.SolanaRawTransactionEvent).Signature()
	}
	return sigs
}

func waitDispatched(t *testing.T, d *fakeDispatcher, n int) {
	t.Helper()
	require.Eventually(t, func() bool { return len(d.dispatched()) >= n }, grpcWaitTimeout, 5*time.Millisecond,
		"expected %d dispatched events", n)
}

// newGrpcSubscriber builds a subscriber with no persisted slot, so it always
// subscribes live, and no backfill RPC.
// newTestGrpcSubscriber builds a subscriber that makes rc.MaxRetries attempts
// instead of common.InfiniteRetries, so a test can watch it give up.
func newTestGrpcSubscriber(n *node.Node, i interactor.TransactionInteractor, d dispatch.Dispatcher, m configurationmanager.FilterConfigurationManager, calc *SolanaStartSlotCalculator, backfill interactor.BlockInteractor, r retry.Retryer, rc *common.RetryConfiguration) *SolanaGrpcTransactionSubscriber {
	return newTestGrpcSubscriberWithStore(n, i, d, m, calc, backfill, &fakeLatestBlockStore{}, r, rc)
}

func newTestGrpcSubscriberWithStore(n *node.Node, i interactor.TransactionInteractor, d dispatch.Dispatcher, m configurationmanager.FilterConfigurationManager, calc *SolanaStartSlotCalculator, backfill interactor.BlockInteractor, latestBlockStore appstore.LatestBlockStore, r retry.Retryer, rc *common.RetryConfiguration) *SolanaGrpcTransactionSubscriber {
	s := NewSolanaGrpcTransactionSubscriber(n, i, d, m, calc, backfill, latestBlockStore, r, rc)
	s.maxAttempts = rc.MaxRetries
	return s
}

func TestNewSolanaGrpcTransactionSubscriber_RetriesIndefinitely(t *testing.T) {
	n := &node.Node{ID: uuid.New(), Name: "node-a"}
	s := NewSolanaGrpcTransactionSubscriber(n, newFakeTransactionInteractor(), &fakeDispatcher{}, singleFilter(n), nil, nil, &fakeLatestBlockStore{}, retry.NewCustomRetryer(), retryConfiguration(1))

	assert.Equal(t, common.InfiniteRetries, s.maxAttempts)
}

func TestNewSolanaGrpcTransactionSubscriber_CheckpointInterval(t *testing.T) {
	t.Run("FromGrpcConfiguration", func(t *testing.T) {
		n := grpcNodeWithCheckpointInterval(t, 30*time.Second)
		s := NewSolanaGrpcTransactionSubscriber(n, newFakeTransactionInteractor(), &fakeDispatcher{}, singleFilter(n), nil, nil, &fakeLatestBlockStore{}, retry.NewCustomRetryer(), retryConfiguration(1))

		assert.Equal(t, 30*time.Second, s.checkpointInterval)
	})

	t.Run("DefaultWithoutGrpcConfiguration", func(t *testing.T) {
		n := &node.Node{ID: uuid.New(), Name: "node-a"}
		s := NewSolanaGrpcTransactionSubscriber(n, newFakeTransactionInteractor(), &fakeDispatcher{}, singleFilter(n), nil, nil, &fakeLatestBlockStore{}, retry.NewCustomRetryer(), retryConfiguration(1))

		assert.Equal(t, node.DefaultGrpcCheckpointInterval, s.checkpointInterval)
	})

	t.Run("DefaultForZeroIntervalNotBuiltWithTheConstructor", func(t *testing.T) {
		n := grpcNodeWithCheckpointInterval(t, 30*time.Second)
		n.Subscription.MethodConfiguration = node.GrpcTransactionSubscriptionMethodConfiguration{Token: "token", BufferSize: 10}
		s := NewSolanaGrpcTransactionSubscriber(n, newFakeTransactionInteractor(), &fakeDispatcher{}, singleFilter(n), nil, nil, &fakeLatestBlockStore{}, retry.NewCustomRetryer(), retryConfiguration(1))

		assert.Equal(t, node.DefaultGrpcCheckpointInterval, s.checkpointInterval)
	})
}

func newGrpcSubscriber(n *node.Node, i *fakeTransactionInteractor, d *fakeDispatcher, m *fakeFilterConfigurationManager, rc *common.RetryConfiguration) *SolanaGrpcTransactionSubscriber {
	return newTestGrpcSubscriber(n, i, d, m, NewSolanaStartSlotCalculator(n, nil, &fakeLatestBlockStore{}), nil, retry.NewCustomRetryer(), rc)
}

// --- tests ---

func TestSolanaGrpcTransactionSubscriber_Subscribe_DispatchesRawTransactionEvents(t *testing.T) {
	n := &node.Node{ID: uuid.New(), Name: "node-a"}
	sub := newSubscription(10)
	sub.txs <- subscriptionTx(100, "sig-1")
	sub.txs <- subscriptionTx(101, "sig-2")
	inter := newFakeTransactionInteractor(sub)
	dispatcher := &fakeDispatcher{}
	filters := &fakeFilterConfigurationManager{filters: []domainfilter.Filter{fakeFilter{nodeID: n.ID, addresses: []string{"addr1"}}}}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	newGrpcSubscriber(n, inter, dispatcher, filters, retryConfiguration(1)).Subscribe(ctx)

	waitDispatched(t, dispatcher, 2)
	cancel()
	inter.waitClosed(t)

	events := dispatcher.dispatched()
	require.Len(t, events, 2)
	first, ok := events[0].(event.SolanaRawTransactionEvent)
	require.True(t, ok, "expected a SolanaRawTransactionEvent, got %T", events[0])
	assert.Equal(t, event.TypeRawTransaction, first.EventType())
	assert.Equal(t, n.ID, first.NodeID())
	assert.Equal(t, "sig-1", first.Signature())
	assert.Equal(t, uint64(100), first.Slot())
	assert.Equal(t, []string{"acc1", "prog1"}, first.Accounts())
	assert.Equal(t, []event.InstructionData{{ProgramID: "prog1", Data: []byte{1}, Accounts: []string{"acc1"}}}, first.Instructions())
	assert.Equal(t, []string{"Program log: ok"}, first.Logs())
	assert.Nil(t, first.Err())
	assert.Equal(t, []string{"sig-1", "sig-2"}, dispatchedSignatures(dispatcher))

	assert.Zero(t, inter.stopCount(), "cancelling the context closes the interactor without Stop")
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_SubscribesToThisNodesFilterAddresses(t *testing.T) {
	n := &node.Node{ID: uuid.New(), Name: "node-a"}
	inter := newFakeTransactionInteractor(newSubscription(1))
	filters := &fakeFilterConfigurationManager{filters: []domainfilter.Filter{
		fakeFilter{nodeID: n.ID, addresses: []string{"addr1", "addr2"}},
		fakeFilter{nodeID: n.ID, addresses: []string{"addr2", "addr3"}}, // addr2 is deduplicated
		fakeFilter{nodeID: uuid.New(), addresses: []string{"other-node-addr"}},
	}}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	newGrpcSubscriber(n, inter, &fakeDispatcher{}, filters, retryConfiguration(1)).Subscribe(ctx)

	require.Eventually(t, func() bool { return inter.getCalls() == 1 }, grpcWaitTimeout, 5*time.Millisecond)
	cancel()
	inter.waitClosed(t)

	inter.mu.Lock()
	defer inter.mu.Unlock()
	got := slices.Clone(inter.addresses[0])
	slices.Sort(got)
	assert.Equal(t, []string{"addr1", "addr2", "addr3"}, got)
	assert.Nil(t, inter.slots[0], "with no persisted slot the subscription starts from now")
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_NoFiltersForNode_DoesNotSubscribe(t *testing.T) {
	n := &node.Node{ID: uuid.New(), Name: "node-a"}
	inter := newFakeTransactionInteractor(newSubscription(1))
	filters := &fakeFilterConfigurationManager{filters: []domainfilter.Filter{
		fakeFilter{nodeID: uuid.New(), addresses: []string{"other-node-addr"}},
	}}

	newGrpcSubscriber(n, inter, &fakeDispatcher{}, filters, retryConfiguration(1)).Subscribe(context.Background())

	inter.waitClosed(t)
	assert.Zero(t, inter.getCalls())
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_FilterLoadError_StopsAfterRetries(t *testing.T) {
	n := &node.Node{ID: uuid.New(), Name: "node-a"}
	inter := newFakeTransactionInteractor(newSubscription(1))
	filters := &fakeFilterConfigurationManager{err: errors.New("db down")}

	newGrpcSubscriber(n, inter, &fakeDispatcher{}, filters, retryConfiguration(2)).Subscribe(context.Background())

	inter.waitClosed(t)
	assert.Equal(t, 2, filters.loadCount(), "every attempt reloads the filters")
	assert.Zero(t, inter.getCalls())
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_InteractorSubscribeError_RetriesThenSubscribes(t *testing.T) {
	n := &node.Node{ID: uuid.New(), Name: "node-a"}
	ok := newSubscription(1)
	ok.txs <- subscriptionTx(1, "sig-1")
	inter := newFakeTransactionInteractor(subscription{err: errors.New("connection refused")}, ok)
	dispatcher := &fakeDispatcher{}
	filters := &fakeFilterConfigurationManager{filters: []domainfilter.Filter{fakeFilter{nodeID: n.ID, addresses: []string{"addr1"}}}}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	newGrpcSubscriber(n, inter, dispatcher, filters, retryConfiguration(2)).Subscribe(ctx)

	waitDispatched(t, dispatcher, 1)
	cancel()
	inter.waitClosed(t)

	assert.Equal(t, 2, inter.getCalls())
	assert.Equal(t, []string{"sig-1"}, dispatchedSignatures(dispatcher))
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_InteractorSubscribeError_StopsAfterRetries(t *testing.T) {
	n := &node.Node{ID: uuid.New(), Name: "node-a"}
	inter := newFakeTransactionInteractor(subscription{err: errors.New("connection refused")})
	filters := &fakeFilterConfigurationManager{filters: []domainfilter.Filter{fakeFilter{nodeID: n.ID, addresses: []string{"addr1"}}}}

	newGrpcSubscriber(n, inter, &fakeDispatcher{}, filters, retryConfiguration(2)).Subscribe(context.Background())

	inter.waitClosed(t)
	assert.Equal(t, 2, inter.getCalls())
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_SubscriptionError_DrainsBufferThenStopsAndResubscribes(t *testing.T) {
	n := &node.Node{ID: uuid.New(), Name: "node-a"}
	first := newSubscription(10)
	first.txs <- subscriptionTx(1, "sig-1")
	first.txs <- subscriptionTx(2, "sig-2")
	first.errs <- errors.New("stream exhausted")
	second := newSubscription(10)
	second.txs <- subscriptionTx(3, "sig-3")

	inter := newFakeTransactionInteractor(first, second)
	dispatcher := &fakeDispatcher{}
	var dispatchedAtStop []string
	inter.onStop = func() { dispatchedAtStop = dispatchedSignatures(dispatcher) }
	filters := &fakeFilterConfigurationManager{filters: []domainfilter.Filter{fakeFilter{nodeID: n.ID, addresses: []string{"addr1"}}}}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	newGrpcSubscriber(n, inter, dispatcher, filters, retryConfiguration(2)).Subscribe(ctx)

	waitDispatched(t, dispatcher, 3)
	cancel()
	inter.waitClosed(t)

	// select picks among ready channels at random, so the error may be seen
	// before either buffered transaction; either way both must be dispatched
	// before Stop.
	assert.ElementsMatch(t, []string{"sig-1", "sig-2"}, dispatchedAtStop, "buffered transactions are drained before Stop")
	assert.Equal(t, 1, inter.stopCount())
	assert.Equal(t, 2, inter.getCalls(), "the subscription is recreated after the error")
	assert.Equal(t, "sig-3", dispatchedSignatures(dispatcher)[2])
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_RecoveredSubscriptionResetsAttempts(t *testing.T) {
	// With 2 attempts: the first subscription fails without delivering anything
	// (attempt 1), the second delivers a transaction and then fails (attempt 2).
	// The delivered transaction resets the attempt count, so a third
	// subscription is still made; without the reset, attempt 2 would be the last.
	n := &node.Node{ID: uuid.New(), Name: "node-a"}
	failing := newSubscription(1)
	failing.errs <- errors.New("stream exhausted")
	recovered := newSubscription(1)
	recovered.txs <- subscriptionTx(1, "sig-1")
	third := newSubscription(1)
	third.txs <- subscriptionTx(2, "sig-2")

	inter := newFakeTransactionInteractor(failing, recovered, third)
	dispatcher := &fakeDispatcher{}
	filters := &fakeFilterConfigurationManager{filters: []domainfilter.Filter{fakeFilter{nodeID: n.ID, addresses: []string{"addr1"}}}}
	// Fail the recovered subscription only once its transaction is dispatched,
	// so the reset is guaranteed to happen first.
	dispatcher.onDispatch = func(e event.Event) {
		if e.(event.SolanaRawTransactionEvent).Signature() == "sig-1" {
			recovered.errs <- errors.New("stream exhausted again")
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	newGrpcSubscriber(n, inter, dispatcher, filters, retryConfiguration(2)).Subscribe(ctx)

	waitDispatched(t, dispatcher, 2)
	cancel()
	inter.waitClosed(t)

	assert.Equal(t, 3, inter.getCalls())
	assert.Equal(t, 2, inter.stopCount())
	assert.Equal(t, []string{"sig-1", "sig-2"}, dispatchedSignatures(dispatcher))
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_SubscriptionError_StopsAfterRetries(t *testing.T) {
	n := &node.Node{ID: uuid.New(), Name: "node-a"}
	first := newSubscription(1)
	first.errs <- errors.New("stream exhausted")
	second := newSubscription(1)
	second.errs <- errors.New("stream exhausted")

	inter := newFakeTransactionInteractor(first, second)
	filters := &fakeFilterConfigurationManager{filters: []domainfilter.Filter{fakeFilter{nodeID: n.ID, addresses: []string{"addr1"}}}}

	newGrpcSubscriber(n, inter, &fakeDispatcher{}, filters, retryConfiguration(2)).Subscribe(context.Background())

	inter.waitClosed(t)
	assert.Equal(t, 2, inter.getCalls())
	assert.Equal(t, 2, inter.stopCount(), "each failed subscription is stopped before retrying")
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_ClosedTransactionChannel_EndsWithoutResubscribing(t *testing.T) {
	n := &node.Node{ID: uuid.New(), Name: "node-a"}
	closedTxs := newSubscription(1)
	closedTxs.txs <- subscriptionTx(1, "sig-1")
	close(closedTxs.txs) // sig-1 is still delivered before the close is seen

	inter := newFakeTransactionInteractor(closedTxs, newSubscription(1))
	dispatcher := &fakeDispatcher{}
	filters := &fakeFilterConfigurationManager{filters: []domainfilter.Filter{fakeFilter{nodeID: n.ID, addresses: []string{"addr1"}}}}

	// Retries are available, but a closed channel must not use them.
	newGrpcSubscriber(n, inter, dispatcher, filters, retryConfiguration(3)).Subscribe(context.Background())

	inter.waitClosed(t)
	assert.Equal(t, []string{"sig-1"}, dispatchedSignatures(dispatcher),
		"no zero-value transaction is dispatched for the closed channel")
	assert.Zero(t, inter.stopCount(), "a closed channel is left to Close, not stopped")
	assert.Equal(t, 1, inter.getCalls(), "a closed channel is not retried")
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_ClosedErrorChannel_DrainsBufferThenEndsWithoutResubscribing(t *testing.T) {
	n := &node.Node{ID: uuid.New(), Name: "node-a"}
	first := newSubscription(10)
	first.txs <- subscriptionTx(1, "sig-1")
	first.txs <- subscriptionTx(2, "sig-2")
	close(first.errs)

	inter := newFakeTransactionInteractor(first, newSubscription(1))
	dispatcher := &fakeDispatcher{}
	filters := &fakeFilterConfigurationManager{filters: []domainfilter.Filter{fakeFilter{nodeID: n.ID, addresses: []string{"addr1"}}}}

	newGrpcSubscriber(n, inter, dispatcher, filters, retryConfiguration(3)).Subscribe(context.Background())

	inter.waitClosed(t)
	assert.ElementsMatch(t, []string{"sig-1", "sig-2"}, dispatchedSignatures(dispatcher), "buffered transactions are drained")
	assert.Zero(t, inter.stopCount(), "a closed channel is left to Close, not stopped")
	assert.Equal(t, 1, inter.getCalls(), "a closed channel is not retried")
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_SubscriptionErrorThenClosedTransactionChannel_EndsKeepingOriginalError(t *testing.T) {
	logger := &errorCapturingLogger{}
	logging.SetDefaultLogger(logger)
	t.Cleanup(func() { logging.SetDefaultLogger(logging.NewSlogLogger(slog.Default())) })

	// With an error queued and txChan closed, select picks either at random: the
	// error first (txChan is then found closed while draining the buffer, and the
	// error must be kept) or the closed txChan first (no error to keep). Repeating
	// the scenario makes the error-first case certain to happen (1 - 2^-50).
	const runs = 50
	streamErr := errors.New("stream exhausted")
	wrapped := 0
	for range runs {
		n := &node.Node{ID: uuid.New(), Name: "node-a"}
		sub := newSubscription(1)
		close(sub.txs)
		sub.errs <- streamErr
		inter := newFakeTransactionInteractor(sub, newSubscription(1))
		filters := &fakeFilterConfigurationManager{filters: []domainfilter.Filter{fakeFilter{nodeID: n.ID, addresses: []string{"addr1"}}}}

		logger.reset()
		newGrpcSubscriber(n, inter, &fakeDispatcher{}, filters, retryConfiguration(3)).Subscribe(context.Background())
		inter.waitClosed(t)

		require.Equal(t, 1, inter.getCalls(), "a closed channel is not retried, even after an error")
		require.Zero(t, inter.stopCount(), "a closed channel is left to Close, not stopped")
		err := logger.lastError(t, "Subscription stopped because the interactor closed its channels")
		require.ErrorIs(t, err, errSubscriptionChannelClosed)
		if errors.Is(err, streamErr) {
			wrapped++
			assert.Equal(t, "subscription channel closed unexpectedly: stream exhausted", err.Error())
		}
	}
	assert.Positive(t, wrapped, "the error-first case never happened")
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_ClosedChannels_EndsWithoutSpinning(t *testing.T) {
	n := &node.Node{ID: uuid.New(), Name: "node-a"}
	closed := newSubscription(1)
	close(closed.txs)
	close(closed.errs)

	inter := newFakeTransactionInteractor(closed)
	dispatcher := &fakeDispatcher{}
	filters := &fakeFilterConfigurationManager{filters: []domainfilter.Filter{fakeFilter{nodeID: n.ID, addresses: []string{"addr1"}}}}

	newGrpcSubscriber(n, inter, dispatcher, filters, retryConfiguration(3)).Subscribe(context.Background())

	inter.waitClosed(t)
	assert.Equal(t, 1, inter.getCalls())
	assert.Zero(t, inter.stopCount())
	assert.Empty(t, dispatcher.dispatched())
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_ClosedChannelAfterRecovery_EndsWithoutResubscribing(t *testing.T) {
	// A closed channel ends the subscription even when it happens on a later
	// subscription, after an ordinary error was retried.
	n := &node.Node{ID: uuid.New(), Name: "node-a"}
	failing := newSubscription(1)
	failing.errs <- errors.New("stream exhausted")
	closing := newSubscription(1)
	closing.txs <- subscriptionTx(1, "sig-1")
	close(closing.txs)

	inter := newFakeTransactionInteractor(failing, closing, newSubscription(1))
	dispatcher := &fakeDispatcher{}
	filters := &fakeFilterConfigurationManager{filters: []domainfilter.Filter{fakeFilter{nodeID: n.ID, addresses: []string{"addr1"}}}}

	newGrpcSubscriber(n, inter, dispatcher, filters, retryConfiguration(3)).Subscribe(context.Background())

	inter.waitClosed(t)
	assert.Equal(t, 2, inter.getCalls(), "the ordinary error is retried, the closed channel is not")
	assert.Equal(t, 1, inter.stopCount(), "only the ordinary error stops the subscription")
	assert.Equal(t, []string{"sig-1"}, dispatchedSignatures(dispatcher))
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_InvalidTransaction_SkippedWithoutStopping(t *testing.T) {
	n := &node.Node{ID: uuid.New(), Name: "node-a"}
	sub := newSubscription(10)
	sub.txs <- subscriptionTx(1, "") // empty signature: NewSolanaTransaction rejects it
	sub.txs <- subscriptionTx(2, "sig-2")
	inter := newFakeTransactionInteractor(sub)
	dispatcher := &fakeDispatcher{}
	filters := &fakeFilterConfigurationManager{filters: []domainfilter.Filter{fakeFilter{nodeID: n.ID, addresses: []string{"addr1"}}}}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	newGrpcSubscriber(n, inter, dispatcher, filters, retryConfiguration(1)).Subscribe(ctx)

	waitDispatched(t, dispatcher, 1)
	cancel()
	inter.waitClosed(t)

	assert.Equal(t, []string{"sig-2"}, dispatchedSignatures(dispatcher))
	assert.Equal(t, 1, inter.getCalls())
	assert.Zero(t, inter.stopCount())
}

// A dispatch error ends the open stream, so the subscription must be stopped
// before resubscribing; otherwise the interactor rejects the new subscription
// because the old one still exists.
func TestSolanaGrpcTransactionSubscriber_Subscribe_DispatchError_StopsAndResubscribes(t *testing.T) {
	n := &node.Node{ID: uuid.New(), Name: "node-a"}
	first := newSubscription(1)
	first.txs <- subscriptionTx(1, "sig-1")
	second := newSubscription(1)
	second.txs <- subscriptionTx(2, "sig-2")
	inter := newFakeTransactionInteractor(first, second)
	dispatcher := &fakeDispatcher{dispatchErr: func(e event.Event) error {
		if e.(event.SolanaRawTransactionEvent).Signature() == "sig-1" {
			return errors.New("store down")
		}
		return nil
	}}
	var getCallsAtStop int
	inter.onStop = func() { getCallsAtStop = inter.getCalls() }

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	newGrpcSubscriber(n, inter, dispatcher, singleFilter(n), retryConfiguration(2)).Subscribe(ctx)

	waitDispatched(t, dispatcher, 2)
	cancel()
	inter.waitClosed(t)

	assert.Equal(t, 1, inter.stopCount(), "the failed subscription is stopped")
	assert.Equal(t, 1, getCallsAtStop, "it is stopped before resubscribing")
	assert.Equal(t, 2, inter.getCalls(), "the subscription is recreated after the dispatch error")
	assert.Equal(t, []string{"sig-1", "sig-2"}, dispatchedSignatures(dispatcher))
}

// A dispatch error while draining the buffer after a stream error must stop
// the subscription too. Through Subscribe, select picks the stream error or a
// buffered transaction at random, so the drain can't be reached for certain;
// calling processBufferAndEnd directly forces it.
func TestSolanaGrpcTransactionSubscriber_ProcessBufferAndEnd_DispatchError_StopsSubscription(t *testing.T) {
	n := &node.Node{ID: uuid.New(), Name: "node-a"}
	inter := newFakeTransactionInteractor()
	dispatchErr := errors.New("store down")
	dispatcher := &fakeDispatcher{dispatchErr: func(event.Event) error { return dispatchErr }}
	s := newGrpcSubscriber(n, inter, dispatcher, singleFilter(n), retryConfiguration(2))
	txs := make(chan block.SolanaSubscriptionUpdate, 1)
	txs <- subscriptionTx(1, "sig-1")

	err := s.processBufferAndEnd(context.Background(), txs, errors.New("stream exhausted"))

	require.ErrorIs(t, err, dispatchErr, "the dispatch error is returned to the retryer")
	assert.Equal(t, 1, inter.stopCount(), "the subscription is stopped so the retry can subscribe again")
	assert.Equal(t, []string{"sig-1"}, dispatchedSignatures(dispatcher))
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_ContextAlreadyCanceled_ReturnsWithoutDispatching(t *testing.T) {
	n := &node.Node{ID: uuid.New(), Name: "node-a"}
	sub := newSubscription(1)
	inter := newFakeTransactionInteractor(sub)
	dispatcher := &fakeDispatcher{}
	filters := &fakeFilterConfigurationManager{filters: []domainfilter.Filter{fakeFilter{nodeID: n.ID, addresses: []string{"addr1"}}}}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	newGrpcSubscriber(n, inter, dispatcher, filters, retryConfiguration(1)).Subscribe(ctx)

	inter.waitClosed(t)
	assert.Empty(t, dispatcher.dispatched())
	assert.Zero(t, inter.stopCount())
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_Panic_Resubscribes(t *testing.T) {
	logger := &recordingLogger{}
	logging.SetDefaultLogger(logger)
	t.Cleanup(func() { logging.SetDefaultLogger(logging.NewSlogLogger(slog.Default())) })

	n := &node.Node{ID: uuid.New(), Name: "node-a"}
	inter := newFakeTransactionInteractor(newSubscription(1))
	inter.panicOnGet = true
	filters := &fakeFilterConfigurationManager{filters: []domainfilter.Filter{fakeFilter{nodeID: n.ID, addresses: []string{"addr1"}}}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	assert.NotPanics(t, func() {
		newGrpcSubscriber(n, inter, &fakeDispatcher{}, filters, retryConfiguration(1)).Subscribe(ctx)
		require.Eventually(t, func() bool { return logger.errorCount() >= 2 }, grpcWaitTimeout, 5*time.Millisecond,
			"the panic must be recovered and logged on every restart")
	})
	assert.GreaterOrEqual(t, inter.stopCount(), 1, "the subscription is stopped before resubscribing")
	cancel()
	inter.waitClosed(t) // the interactor is closed once the subscription ends
}

// errorCapturingLogger is a hand-written test double for logging.Logger that
// records the "error" argument of every ErrorWithCtx call, by message.
type errorCapturingLogger struct {
	mu     sync.Mutex
	errors map[string]error
}

func (l *errorCapturingLogger) Debug(string, ...any)                         {}
func (l *errorCapturingLogger) Info(string, ...any)                          {}
func (l *errorCapturingLogger) Warn(string, ...any)                          {}
func (l *errorCapturingLogger) Error(string, ...any)                         {}
func (l *errorCapturingLogger) DebugWithCtx(context.Context, string, ...any) {}
func (l *errorCapturingLogger) InfoWithCtx(context.Context, string, ...any)  {}
func (l *errorCapturingLogger) WarnWithCtx(context.Context, string, ...any)  {}
func (l *errorCapturingLogger) ErrorWithCtx(_ context.Context, msg string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.errors == nil {
		l.errors = map[string]error{}
	}
	for i := 0; i+1 < len(args); i += 2 {
		if args[i] == "error" {
			err, _ := args[i+1].(error)
			l.errors[msg] = err
		}
	}
}

func (l *errorCapturingLogger) reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.errors = nil
}

func (l *errorCapturingLogger) lastError(t *testing.T, msg string) error {
	t.Helper()
	var err error
	require.Eventually(t, func() bool {
		l.mu.Lock()
		defer l.mu.Unlock()
		var ok bool
		err, ok = l.errors[msg]
		return ok
	}, grpcWaitTimeout, 5*time.Millisecond, "no %q error logged", msg)
	return err
}

// --- gap recovery ---

func slotPtr(slot uint64) *uint64 { return &slot }

// newGrpcNodeWithBackfill builds a valid GRPC node with a backfill RPC.
func newGrpcNodeWithBackfill(t *testing.T) *node.Node {
	t.Helper()
	endpoint, err := common.NewConnectionEndpointFromURL("http://localhost:10000")
	require.NoError(t, err)
	connection, err := common.NewHttpConnection(endpoint, common.DefaultRetryConfiguration(), nil)
	require.NoError(t, err)
	grpc, err := node.NewGrpcTransactionSubscriptionMethodConfiguration("token", 10, 0, 0)
	require.NoError(t, err)
	subscription, err := node.NewSubscriptionConfiguration(grpc, 0, false)
	require.NoError(t, err)

	rpcEndpoint, err := common.NewConnectionEndpointFromURL("http://localhost:8899")
	require.NoError(t, err)
	rpcConnection, err := common.NewHttpConnection(rpcEndpoint, common.DefaultRetryConfiguration(), nil)
	require.NoError(t, err)
	poll, err := node.NewPollBlockSubscriptionMethodConfiguration(time.Millisecond, 0)
	require.NoError(t, err)
	rpcSubscription, err := node.NewSubscriptionConfiguration(poll, 0, false)
	require.NoError(t, err)
	backfillRpc, err := node.NewBackfillRpc(rpcConnection, rpcSubscription)
	require.NoError(t, err)

	n, err := node.NewSolanaNode(uuid.New(), "node-a", connection, subscription, common.CommitmentConfirmed, &backfillRpc, nil, nil)
	require.NoError(t, err)
	return n
}

// persistingDispatcher records events like fakeDispatcher and, as the
// LatestBlockStorePermanentTrigger would, persists each dispatched slot.
func persistingDispatcher(store *fakeLatestBlockStore) *fakeDispatcher {
	return &fakeDispatcher{onDispatch: func(e event.Event) {
		if slotEvent, ok := e.(event.SlotEvent); ok {
			store.latestSlot = slotEvent.Slot()
		}
	}}
}

func singleFilter(n *node.Node) *fakeFilterConfigurationManager {
	return &fakeFilterConfigurationManager{filters: []domainfilter.Filter{fakeFilter{nodeID: n.ID, addresses: []string{"addr1"}}}}
}

// subscribeOnce runs the subscriber until its first Subscribe call and
// returns the slot it subscribed from.
func subscribeOnce(t *testing.T, s *SolanaGrpcTransactionSubscriber, inter *fakeTransactionInteractor) *uint64 {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.Subscribe(ctx)

	require.Eventually(t, func() bool { return inter.getCalls() == 1 }, grpcWaitTimeout, 5*time.Millisecond)
	cancel()
	inter.waitClosed(t)

	inter.mu.Lock()
	defer inter.mu.Unlock()
	return inter.slots[0]
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_NoPersistedSlot_SubscribesLive(t *testing.T) {
	n := newGrpcNodeWithBackfill(t)
	inter := newFakeTransactionInteractor(newSubscription(1))
	inter.firstAvailable = []*uint64{slotPtr(100)}
	dispatcher := &fakeDispatcher{}
	s := newTestGrpcSubscriber(n, inter, dispatcher, singleFilter(n), NewSolanaStartSlotCalculator(n, &fakeBlockInteractor{slot: 1000}, &fakeLatestBlockStore{}), &fakeBlockInteractor{slot: 1000}, retry.NewCustomRetryer(), retryConfiguration(1))

	assert.Nil(t, subscribeOnce(t, s, inter))
	assert.Empty(t, dispatcher.dispatched(), "nothing to backfill on a first run")
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_PersistedSlotInsideReplayWindow_ReplaysFromPersistedSlot(t *testing.T) {
	n := newGrpcNodeWithBackfill(t)
	inter := newFakeTransactionInteractor(newSubscription(1))
	inter.firstAvailable = []*uint64{slotPtr(100)}
	dispatcher := &fakeDispatcher{}
	s := newTestGrpcSubscriber(n, inter, dispatcher, singleFilter(n), NewSolanaStartSlotCalculator(n, &fakeBlockInteractor{slot: 1000}, &fakeLatestBlockStore{latestSlot: 150}), &fakeBlockInteractor{slot: 1000}, retry.NewCustomRetryer(), retryConfiguration(1))

	assert.Equal(t, slotPtr(150), subscribeOnce(t, s, inter), "the persisted slot is replayed as gRPC may have processed it only partly")
	assert.Empty(t, dispatcher.dispatched())
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_PersistedSlotJustBeforeReplayWindow_BackfillsFromPersistedSlot(t *testing.T) {
	n := newGrpcNodeWithBackfill(t)
	inter := newFakeTransactionInteractor(newSubscription(1))
	inter.firstAvailable = []*uint64{slotPtr(100)}
	dispatcher := &fakeDispatcher{}
	s := newTestGrpcSubscriber(n, inter, dispatcher, singleFilter(n), NewSolanaStartSlotCalculator(n, &fakeBlockInteractor{slot: 1000}, &fakeLatestBlockStore{latestSlot: 99}), &fakeBlockInteractor{slot: 1000}, retry.NewCustomRetryer(), retryConfiguration(1))

	assert.Equal(t, slotPtr(100), subscribeOnce(t, s, inter))
	expected := slotRange(99, 99)
	assert.Equal(t, expected, dispatchedOrder(dispatcher), "missing slot is backfilled")
	for _, e := range dispatcher.dispatched() {
		assert.Equal(t, n.ID, e.NodeID(), "backfilled slots belong to the node")
	}
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_PersistedSlotBeforeReplayWindow_BackfillsUntilInsideWindow(t *testing.T) {
	n := newGrpcNodeWithBackfill(t)
	inter := newFakeTransactionInteractor(newSubscription(1))
	// The window moves on during the first backfill, so a second, shorter one is needed
	inter.firstAvailable = []*uint64{slotPtr(60), slotPtr(63)}
	store := &fakeLatestBlockStore{latestSlot: 50}
	dispatcher := persistingDispatcher(store)
	s := newTestGrpcSubscriber(n, inter, dispatcher, singleFilter(n), NewSolanaStartSlotCalculator(n, &fakeBlockInteractor{slot: 1000}, store), &fakeBlockInteractor{slot: 1000}, retry.NewCustomRetryer(), retryConfiguration(1))

	assert.Equal(t, slotPtr(63), subscribeOnce(t, s, inter))
	// Each backfill starts at the persisted slot again, as a streamed slot may have been only partly processed
	expected := append(slotRange(50, 59), slotRange(59, 62)...)
	assert.Equal(t, expected, dispatchedOrder(dispatcher), "every missing slot is backfilled, excluding the first available one")
	for _, e := range dispatcher.dispatched() {
		assert.Equal(t, n.ID, e.NodeID(), "backfilled slots belong to the node")
	}
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_BackfillEndsOnSkippedSlot_ReplaysFromFirstAvailableSlot(t *testing.T) {
	n := newGrpcNodeWithBackfill(t)
	inter := newFakeTransactionInteractor(newSubscription(1))
	inter.firstAvailable = []*uint64{slotPtr(60)}
	store := &fakeLatestBlockStore{latestSlot: 50}
	dispatcher := &fakeDispatcher{onDispatch: func(e event.Event) {
		// Slot 59 is skipped, so it persists no block and the store keeps 58
		if slotEvent, ok := e.(event.SlotEvent); ok && slotEvent.Slot() != 59 {
			store.latestSlot = slotEvent.Slot()
		}
	}}
	s := newTestGrpcSubscriber(n, inter, dispatcher, singleFilter(n), NewSolanaStartSlotCalculator(n, &fakeBlockInteractor{slot: 1000}, store), &fakeBlockInteractor{slot: 1000}, retry.NewCustomRetryer(), retryConfiguration(1))

	assert.Equal(t, slotPtr(60), subscribeOnce(t, s, inter))
	assert.Equal(t, slotRange(50, 59), dispatchedOrder(dispatcher), "backfilled once, not again because 59 persisted nothing")
	inter.mu.Lock()
	defer inter.mu.Unlock()
	assert.Equal(t, 2, inter.firstAvailableCalls)
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_BackfillCreatesFilter_StreamsItsAddress(t *testing.T) {
	n := newGrpcNodeWithBackfill(t)
	inter := newFakeTransactionInteractor(newSubscription(1))
	inter.firstAvailable = []*uint64{slotPtr(53)}
	store := &fakeLatestBlockStore{latestSlot: 50}
	filters := singleFilter(n)
	dispatcher := persistingDispatcher(store)
	persist := dispatcher.onDispatch
	dispatcher.onDispatch = func(e event.Event) {
		persist(e)
		// A dynamic filter created from an event found during the backfill
		filters.mu.Lock()
		filters.filters = []domainfilter.Filter{fakeFilter{nodeID: n.ID, addresses: []string{"addr1", "addr2"}}}
		filters.mu.Unlock()
	}
	s := newTestGrpcSubscriber(n, inter, dispatcher, filters, NewSolanaStartSlotCalculator(n, &fakeBlockInteractor{slot: 1000}, store), &fakeBlockInteractor{slot: 1000}, retry.NewCustomRetryer(), retryConfiguration(1))

	subscribeOnce(t, s, inter)

	inter.mu.Lock()
	defer inter.mu.Unlock()
	got := slices.Clone(inter.addresses[0])
	slices.Sort(got)
	assert.Equal(t, []string{"addr1", "addr2"}, got)
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_GapOutsideWindowWithoutBackfill_ReplaysFromFirstAvailableSlot(t *testing.T) {
	n := newGrpcNodeWithBackfill(t)
	inter := newFakeTransactionInteractor(newSubscription(1))
	inter.firstAvailable = []*uint64{slotPtr(100)}
	dispatcher := &fakeDispatcher{}
	logger := &warnCapturingLogger{}
	logging.SetDefaultLogger(logger)
	t.Cleanup(func() { logging.SetDefaultLogger(logging.NewSlogLogger(slog.Default())) })
	s := newTestGrpcSubscriber(n, inter, dispatcher, singleFilter(n), NewSolanaStartSlotCalculator(n, nil, &fakeLatestBlockStore{latestSlot: 50}), nil, retry.NewCustomRetryer(), retryConfiguration(1))

	assert.Equal(t, slotPtr(100), subscribeOnce(t, s, inter))
	assert.Empty(t, dispatcher.dispatched())
	assert.True(t, logger.hasWarn("Slots outside the GRPC replay window are lost because the node has no backfill RPC"))
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_NoReplayWindow_SubscribesLiveWithoutBackfilling(t *testing.T) {
	n := newGrpcNodeWithBackfill(t)
	inter := newFakeTransactionInteractor(newSubscription(1)) // GetFirstAvailableSlot returns nil
	dispatcher := &fakeDispatcher{}
	logger := &warnCapturingLogger{}
	logging.SetDefaultLogger(logger)
	t.Cleanup(func() { logging.SetDefaultLogger(logging.NewSlogLogger(slog.Default())) })
	blockInteractor := &fakeBlockInteractor{slot: 1000}
	s := newTestGrpcSubscriber(n, inter, dispatcher, singleFilter(n), NewSolanaStartSlotCalculator(n, blockInteractor, &fakeLatestBlockStore{latestSlot: 50}), blockInteractor, retry.NewCustomRetryer(), retryConfiguration(1))

	assert.Nil(t, subscribeOnce(t, s, inter))
	assert.Empty(t, dispatcher.dispatched(), "the backfill RPC is not used without a replay window")
	assert.True(t, logger.hasWarn("GRPC server has no replay window, slots after the start slot are not recovered"))
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_EmptyReplayWindow_SubscribesLiveAsWithoutReplayWindow(t *testing.T) {
	n := newGrpcNodeWithBackfill(t)
	inter := newFakeTransactionInteractor(newSubscription(1))
	// Yellowstone reports math.MaxUint64 while its replay window is still empty
	inter.firstAvailable = []*uint64{slotPtr(math.MaxUint64)}
	dispatcher := &fakeDispatcher{}
	blockInteractor := &fakeBlockInteractor{slot: 1000}
	s := newTestGrpcSubscriber(n, inter, dispatcher, singleFilter(n), NewSolanaStartSlotCalculator(n, blockInteractor, &fakeLatestBlockStore{latestSlot: 50}), blockInteractor, retry.NewCustomRetryer(), retryConfiguration(1))

	assert.Nil(t, subscribeOnce(t, s, inter), "the stream starts live instead of backfilling up to math.MaxUint64")
	assert.Empty(t, dispatcher.dispatched())
}

// --- gap recovery: initial cursor ---

func TestSolanaGrpcTransactionSubscriber_Subscribe_NoPersistedSlot_InitialCursorInsideReplayWindow_ReplaysFromInitialCursor(t *testing.T) {
	n := newGrpcNodeWithBackfill(t)
	n.Subscription.InitialCursor = 150
	inter := newFakeTransactionInteractor(newSubscription(1))
	inter.firstAvailable = []*uint64{slotPtr(100)}
	dispatcher := &fakeDispatcher{}
	s := newTestGrpcSubscriber(n, inter, dispatcher, singleFilter(n), NewSolanaStartSlotCalculator(n, &fakeBlockInteractor{slot: 1000}, &fakeLatestBlockStore{}), &fakeBlockInteractor{slot: 1000}, retry.NewCustomRetryer(), retryConfiguration(1))

	assert.Equal(t, slotPtr(150), subscribeOnce(t, s, inter))
	assert.Empty(t, dispatcher.dispatched(), "nothing to backfill when the initial cursor is inside the replay window")
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_NoPersistedSlot_InitialCursorAtReplayWindowStart_ReplaysFromInitialCursor(t *testing.T) {
	n := newGrpcNodeWithBackfill(t)
	n.Subscription.InitialCursor = 100
	inter := newFakeTransactionInteractor(newSubscription(1))
	inter.firstAvailable = []*uint64{slotPtr(100)}
	dispatcher := &fakeDispatcher{}
	s := newTestGrpcSubscriber(n, inter, dispatcher, singleFilter(n), NewSolanaStartSlotCalculator(n, &fakeBlockInteractor{slot: 1000}, &fakeLatestBlockStore{}), &fakeBlockInteractor{slot: 1000}, retry.NewCustomRetryer(), retryConfiguration(1))

	assert.Equal(t, slotPtr(100), subscribeOnce(t, s, inter))
	assert.Empty(t, dispatcher.dispatched())
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_NoPersistedSlot_InitialCursorBeforeReplayWindow_BackfillsFromInitialCursor(t *testing.T) {
	n := newGrpcNodeWithBackfill(t)
	n.Subscription.InitialCursor = 95
	inter := newFakeTransactionInteractor(newSubscription(1))
	inter.firstAvailable = []*uint64{slotPtr(100)}
	store := &fakeLatestBlockStore{}
	dispatcher := persistingDispatcher(store)
	s := newTestGrpcSubscriber(n, inter, dispatcher, singleFilter(n), NewSolanaStartSlotCalculator(n, &fakeBlockInteractor{slot: 1000}, store), &fakeBlockInteractor{slot: 1000}, retry.NewCustomRetryer(), retryConfiguration(1))

	assert.Equal(t, slotPtr(100), subscribeOnce(t, s, inter))
	assert.Equal(t, slotRange(95, 99), dispatchedOrder(dispatcher), "the slots from the initial cursor up to the replay window are backfilled")
	for _, e := range dispatcher.dispatched() {
		assert.Equal(t, n.ID, e.NodeID(), "backfilled slots belong to the node")
	}
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_NoPersistedSlot_InitialCursorBeforeReplayWindowWithoutBackfill_ReplaysFromFirstAvailableSlot(t *testing.T) {
	n := newGrpcNodeWithBackfill(t)
	n.Subscription.InitialCursor = 50
	inter := newFakeTransactionInteractor(newSubscription(1))
	inter.firstAvailable = []*uint64{slotPtr(100)}
	dispatcher := &fakeDispatcher{}
	logger := &warnCapturingLogger{}
	logging.SetDefaultLogger(logger)
	t.Cleanup(func() { logging.SetDefaultLogger(logging.NewSlogLogger(slog.Default())) })
	s := newTestGrpcSubscriber(n, inter, dispatcher, singleFilter(n), NewSolanaStartSlotCalculator(n, nil, &fakeLatestBlockStore{}), nil, retry.NewCustomRetryer(), retryConfiguration(1))

	assert.Equal(t, slotPtr(100), subscribeOnce(t, s, inter))
	assert.Empty(t, dispatcher.dispatched())
	assert.True(t, logger.hasWarn("Slots outside the GRPC replay window are lost because the node has no backfill RPC"))
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_NoPersistedSlot_InitialCursorWithoutReplayWindow_SubscribesLive(t *testing.T) {
	n := newGrpcNodeWithBackfill(t)
	n.Subscription.InitialCursor = 50
	inter := newFakeTransactionInteractor(newSubscription(1)) // GetFirstAvailableSlot returns nil
	dispatcher := &fakeDispatcher{}
	logger := &warnCapturingLogger{}
	logging.SetDefaultLogger(logger)
	t.Cleanup(func() { logging.SetDefaultLogger(logging.NewSlogLogger(slog.Default())) })
	blockInteractor := &fakeBlockInteractor{slot: 1000}
	s := newTestGrpcSubscriber(n, inter, dispatcher, singleFilter(n), NewSolanaStartSlotCalculator(n, blockInteractor, &fakeLatestBlockStore{}), blockInteractor, retry.NewCustomRetryer(), retryConfiguration(1))

	assert.Nil(t, subscribeOnce(t, s, inter))
	assert.Empty(t, dispatcher.dispatched(), "the backfill RPC is not used without a replay window")
	assert.True(t, logger.hasWarn("GRPC server has no replay window, slots after the start slot are not recovered"))
	inter.mu.Lock()
	defer inter.mu.Unlock()
	assert.Equal(t, 1, inter.firstAvailableCalls, "the replay window is checked when an initial cursor is configured")
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_NoPersistedSlotNorInitialCursor_DoesNotCheckReplayWindow(t *testing.T) {
	n := newGrpcNodeWithBackfill(t)
	inter := newFakeTransactionInteractor(newSubscription(1))
	inter.firstAvailable = []*uint64{slotPtr(100)}
	s := newTestGrpcSubscriber(n, inter, &fakeDispatcher{}, singleFilter(n), NewSolanaStartSlotCalculator(n, &fakeBlockInteractor{slot: 1000}, &fakeLatestBlockStore{}), &fakeBlockInteractor{slot: 1000}, retry.NewCustomRetryer(), retryConfiguration(1))

	assert.Nil(t, subscribeOnce(t, s, inter))
	inter.mu.Lock()
	defer inter.mu.Unlock()
	assert.Zero(t, inter.firstAvailableCalls, "the stream starts live without asking for the replay window")
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_PersistedSlot_TakesPrecedenceOverInitialCursor(t *testing.T) {
	n := newGrpcNodeWithBackfill(t)
	n.Subscription.InitialCursor = 120
	inter := newFakeTransactionInteractor(newSubscription(1))
	inter.firstAvailable = []*uint64{slotPtr(100)}
	dispatcher := &fakeDispatcher{}
	s := newTestGrpcSubscriber(n, inter, dispatcher, singleFilter(n), NewSolanaStartSlotCalculator(n, &fakeBlockInteractor{slot: 1000}, &fakeLatestBlockStore{latestSlot: 150}), &fakeBlockInteractor{slot: 1000}, retry.NewCustomRetryer(), retryConfiguration(1))

	assert.Equal(t, slotPtr(150), subscribeOnce(t, s, inter), "the initial cursor only applies when no slot was persisted")
	assert.Empty(t, dispatcher.dispatched())
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_PersistedSlotBeforeReplayWindow_BackfillsFromPersistedSlotNotInitialCursor(t *testing.T) {
	n := newGrpcNodeWithBackfill(t)
	n.Subscription.InitialCursor = 10
	inter := newFakeTransactionInteractor(newSubscription(1))
	inter.firstAvailable = []*uint64{slotPtr(100)}
	store := &fakeLatestBlockStore{latestSlot: 97}
	dispatcher := persistingDispatcher(store)
	s := newTestGrpcSubscriber(n, inter, dispatcher, singleFilter(n), NewSolanaStartSlotCalculator(n, &fakeBlockInteractor{slot: 1000}, store), &fakeBlockInteractor{slot: 1000}, retry.NewCustomRetryer(), retryConfiguration(1))

	assert.Equal(t, slotPtr(100), subscribeOnce(t, s, inter))
	assert.Equal(t, slotRange(97, 99), dispatchedOrder(dispatcher))
}

// dispatchedOrder describes every dispatched event in order: "slot:<n>" for a
// slot event and "tx:<signature>" for a raw transaction event.
func dispatchedOrder(d *fakeDispatcher) []string {
	events := d.dispatched()
	order := make([]string, len(events))
	for i, e := range events {
		switch e := e.(type) {
		case event.SlotEvent:
			order[i] = fmt.Sprintf("slot:%d", e.Slot())
		case event.SolanaRawTransactionEvent:
			order[i] = "tx:" + e.Signature()
		default:
			order[i] = fmt.Sprintf("%T", e)
		}
	}
	return order
}

func slotRange(from, to uint64) []string {
	order := make([]string, 0, to-from+1)
	for slot := from; slot <= to; slot++ {
		order = append(order, fmt.Sprintf("slot:%d", slot))
	}
	return order
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_LatestSlotError_StopsAfterRetries(t *testing.T) {
	n := newGrpcNodeWithBackfill(t)
	inter := newFakeTransactionInteractor(newSubscription(1))
	s := newTestGrpcSubscriber(n, inter, &fakeDispatcher{}, singleFilter(n), NewSolanaStartSlotCalculator(n, &fakeBlockInteractor{slot: 1000}, &fakeLatestBlockStore{latestErr: errors.New("db down")}), &fakeBlockInteractor{slot: 1000}, retry.NewCustomRetryer(), retryConfiguration(2))

	s.Subscribe(context.Background())

	inter.waitClosed(t)
	assert.Zero(t, inter.getCalls())
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_FirstAvailableSlotError_StopsAfterRetries(t *testing.T) {
	n := newGrpcNodeWithBackfill(t)
	inter := newFakeTransactionInteractor(newSubscription(1))
	inter.firstAvailableErr = errors.New("unavailable")
	s := newTestGrpcSubscriber(n, inter, &fakeDispatcher{}, singleFilter(n), NewSolanaStartSlotCalculator(n, &fakeBlockInteractor{slot: 1000}, &fakeLatestBlockStore{latestSlot: 50}), &fakeBlockInteractor{slot: 1000}, retry.NewCustomRetryer(), retryConfiguration(2))

	s.Subscribe(context.Background())

	inter.waitClosed(t)
	assert.Zero(t, inter.getCalls())
	inter.mu.Lock()
	defer inter.mu.Unlock()
	assert.Equal(t, 2, inter.firstAvailableCalls, "every attempt restarts the recovery")
}

// A panic in the backfill is returned by it as an error, so it counts as a
// failed attempt: the subscription retries the gap recovery, dispatches the
// slot again and then starts the stream.
func TestSolanaGrpcTransactionSubscriber_Subscribe_BackfillPanic_CountsAsFailedAttempt(t *testing.T) {
	n := newGrpcNodeWithBackfill(t)
	inter := newFakeTransactionInteractor(newSubscription(1))
	inter.firstAvailable = []*uint64{slotPtr(100)}
	var mu sync.Mutex
	calls := 0
	dispatcher := &fakeDispatcher{onDispatch: func(event.Event) {
		mu.Lock()
		calls++
		first := calls == 1
		mu.Unlock()
		if first {
			panic("slot processing exploded")
		}
	}}
	backfill := &fakeBlockInteractor{slot: 1000, blocks: []uint64{60}}
	s := newTestGrpcSubscriber(n, inter, dispatcher, singleFilter(n), NewSolanaStartSlotCalculator(n, backfill, &fakeLatestBlockStore{latestSlot: 50}), backfill, retry.NewCustomRetryer(), retryConfiguration(2))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	s.Subscribe(ctx)

	require.Eventually(t, func() bool { return inter.getCalls() == 1 }, grpcWaitTimeout, 10*time.Millisecond, "the stream starts once the backfill succeeds")
	cancel()
	inter.waitClosed(t)
	assert.Equal(t, []uint64{60, 60}, dispatcher.dispatchedSlots())
}

// A panic while processing the stream resubscribes: the subscription is
// stopped, so the stream isn't left open, and started again.
func TestSolanaGrpcTransactionSubscriber_Subscribe_PanicInStream_StopsAndResubscribes(t *testing.T) {
	n := &node.Node{ID: uuid.New(), Name: "node-a"}
	first, second := newSubscription(1), newSubscription(1)
	first.txs <- subscriptionTx(100, "sig-1")
	second.txs <- subscriptionTx(100, "sig-1")
	inter := newFakeTransactionInteractor(first, second)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var mu sync.Mutex
	calls := 0
	dispatcher := &fakeDispatcher{onDispatch: func(event.Event) {
		mu.Lock()
		calls++
		firstCall := calls == 1
		mu.Unlock()
		if firstCall {
			panic("transaction processing exploded")
		}
		cancel()
	}}

	newGrpcSubscriber(n, inter, dispatcher, singleFilter(n), retryConfiguration(1)).Subscribe(ctx)

	inter.waitClosed(t)
	assert.Equal(t, 2, inter.getCalls(), "the subscription is opened again after the panic")
	assert.Equal(t, 1, inter.stopCount(), "the panicked subscription is stopped before resubscribing")
	assert.Len(t, dispatcher.dispatched(), 2)
}

// warnCapturingLogger is a hand-written test double for logging.Logger that
// records the message of every WarnWithCtx call.
type warnCapturingLogger struct {
	mu    sync.Mutex
	warns []string
}

func (l *warnCapturingLogger) Debug(string, ...any)                         {}
func (l *warnCapturingLogger) Info(string, ...any)                          {}
func (l *warnCapturingLogger) Warn(string, ...any)                          {}
func (l *warnCapturingLogger) Error(string, ...any)                         {}
func (l *warnCapturingLogger) DebugWithCtx(context.Context, string, ...any) {}
func (l *warnCapturingLogger) InfoWithCtx(context.Context, string, ...any)  {}
func (l *warnCapturingLogger) ErrorWithCtx(context.Context, string, ...any) {}
func (l *warnCapturingLogger) WarnWithCtx(_ context.Context, msg string, _ ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.warns = append(l.warns, msg)
}

func (l *warnCapturingLogger) hasWarn(msg string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Contains(l.warns, msg)
}
