//go:build test

package subscription

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/dispatch"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/error"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/interactor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/logging"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/retry"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/trigger"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/node"
)

// --- stubs ---

// fakeDispatcher is a hand-written test double for dispatch.Dispatcher.
// onDispatch, if set, is invoked synchronously after recording each event,
// letting tests cancel the subscriber's context from inside the loop it drives.
type fakeDispatcher struct {
	mu         sync.Mutex
	events     []event.Event
	onDispatch func(e event.Event)
	// dispatchErr, when set, decides the error Dispatch returns for e.
	dispatchErr func(e event.Event) error
}

func (d *fakeDispatcher) Dispatch(_ context.Context, e event.Event) error {
	d.mu.Lock()
	d.events = append(d.events, e)
	cb, errFor := d.onDispatch, d.dispatchErr
	d.mu.Unlock()
	if cb != nil {
		cb(e)
	}
	if errFor != nil {
		return errFor(e)
	}
	return nil
}

func (d *fakeDispatcher) AddTrigger(trigger.Trigger) {}

// EventTriggers and DecodeEvent are not used by these tests.
func (d *fakeDispatcher) EventTriggers(event.Event) map[string]trigger.Trigger { return nil }
func (d *fakeDispatcher) DecodeEvent(eventType string, _ []byte) (event.Event, error) {
	return nil, errors.New("fakeDispatcher: DecodeEvent not supported: " + eventType)
}

func (d *fakeDispatcher) dispatched() []event.Event {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]event.Event(nil), d.events...)
}

func (d *fakeDispatcher) dispatchedSlots() []uint64 {
	events := d.dispatched()
	slots := make([]uint64, len(events))
	for i, e := range events {
		slots[i] = e.(event.SlotEvent).Slot()
	}
	return slots
}

// fastRetryConfiguration makes CustomRetryer fail immediately (no sleep)
// after a single attempt: CustomRetryer requires delay/maxDelay of at least
// a second, but only sleeps between attempts, and MaxRetries: 1 means there
// is no attempt after the first to sleep before.
func fastRetryConfiguration() *common.RetryConfiguration {
	return &common.RetryConfiguration{
		MaxRetries:   1,
		InitialDelay: time.Second,
		MaxDelay:     time.Second,
		Multiplier:   1,
	}
}

// newPollNode builds a Node configured for POLL subscription with the given
// interval and the default MaxSlotRange, which is all handleSlots' type
// assertion on MethodConfiguration needs.
// newTestPollSubscriber builds a subscriber that makes rc.MaxRetries attempts
// instead of common.InfiniteRetries, so a test can watch it give up.
func newTestPollSubscriber(n *node.Node, blockInteractor interactor.BlockInteractor, dispatcher dispatch.Dispatcher, startSlotCalculator *SolanaStartSlotCalculator, retryer retry.Retryer, rc *common.RetryConfiguration) *SolanaPollSlotSubscriber {
	s := NewSolanaPollSlotSubscriber(n, blockInteractor, dispatcher, startSlotCalculator, retryer, rc)
	s.maxAttempts = rc.MaxRetries
	return s
}

func TestNewSolanaPollSlotSubscriber_RetriesIndefinitely(t *testing.T) {
	s := NewSolanaPollSlotSubscriber(newPollNode(t, time.Hour), &fakeBlockInteractor{}, &fakeDispatcher{}, nil, retry.NewCustomRetryer(), fastRetryConfiguration())

	assert.Equal(t, common.InfiniteRetries, s.maxAttempts)
}

func newPollNode(t *testing.T, interval time.Duration) *node.Node {
	t.Helper()
	return newPollNodeWithMaxSlotRange(t, interval, 0)
}

func newPollNodeWithMaxSlotRange(t *testing.T, interval time.Duration, maxSlotRange uint64) *node.Node {
	t.Helper()
	method, err := node.NewPollBlockSubscriptionMethodConfiguration(interval, maxSlotRange)
	require.NoError(t, err)
	subscription, err := node.NewSubscriptionConfiguration(method, 0, false)
	require.NoError(t, err)
	return &node.Node{ID: uuid.New(), Subscription: subscription}
}

// --- tests ---

func TestSolanaPollSlotSubscriber_HandleSlots_StartSlotZero_UsesStartSlotCalculator(t *testing.T) {
	store := &fakeLatestBlockStore{}
	calc := NewSolanaStartSlotCalculator(&node.Node{ID: uuid.New()}, &fakeBlockInteractor{slot: 500}, store)

	dispatcher := &fakeDispatcher{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dispatcher.onDispatch = func(event.Event) { cancel() }

	s := newTestPollSubscriber(newPollNode(t, time.Hour), &fakeBlockInteractor{slot: 500}, dispatcher, calc, retry.NewCustomRetryer(), fastRetryConfiguration())

	err := s.handleSlots(ctx)

	assert.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, []uint64{500}, dispatcher.dispatchedSlots())
	assert.Equal(t, uint64(501), s.slot)
}

func TestSolanaPollSlotSubscriber_HandleSlots_StartSlotCalculatorError_StopsLoop(t *testing.T) {
	dbErr := errors.New("connection reset")
	store := &fakeLatestBlockStore{latestErr: dbErr}
	calc := NewSolanaStartSlotCalculator(&node.Node{ID: uuid.New()}, &fakeBlockInteractor{}, store)

	dispatcher := &fakeDispatcher{}
	s := newTestPollSubscriber(newPollNode(t, time.Hour), &fakeBlockInteractor{}, dispatcher, calc, retry.NewCustomRetryer(), fastRetryConfiguration())

	done := make(chan error, 1)
	go func() { done <- s.handleSlots(context.Background()) }()

	select {
	case err := <-done:
		assert.ErrorIs(t, err, dbErr)
	case <-time.After(time.Second):
		t.Fatal("handleSlots did not return after a start-slot-calculator error")
	}

	assert.Empty(t, dispatcher.dispatched())
	assert.Equal(t, uint64(0), s.slot)
}

func TestSolanaPollSlotSubscriber_HandleSlots_DispatchesSequentialSlotsWhileCaughtUp(t *testing.T) {
	dispatcher := &fakeDispatcher{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dispatcher.onDispatch = func(event.Event) {
		if len(dispatcher.dispatched()) >= 3 {
			cancel()
		}
	}

	s := newTestPollSubscriber(newPollNode(t, time.Hour), &fakeBlockInteractor{slot: 15}, dispatcher, nil, retry.NewCustomRetryer(), fastRetryConfiguration())
	s.slot = 10

	err := s.handleSlots(ctx)

	assert.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, []uint64{10, 11, 12}, dispatcher.dispatchedSlots())
	assert.Equal(t, uint64(13), s.slot)
}

// Only the slots GetBlocks lists are dispatched: skipped slots never reach
// the slot processor, and the subscriber still moves past them.
func TestSolanaPollSlotSubscriber_HandleSlots_SkipsSlotsWithoutBlock(t *testing.T) {
	n := newPollNode(t, time.Hour)
	finalSlot := uint64(16)
	n.Subscription.FinalSlot = &finalSlot
	blockInteractor := &fakeBlockInteractor{slot: 15, blocks: []uint64{10, 12, 15}}
	dispatcher := &fakeDispatcher{}
	s := newTestPollSubscriber(n, blockInteractor, dispatcher, nil, retry.NewCustomRetryer(), fastRetryConfiguration())
	s.slot = 10

	err := s.handleSlots(context.Background())

	require.NoError(t, err)
	assert.Equal(t, []uint64{10, 12, 15}, dispatcher.dispatchedSlots())
	assert.Equal(t, [][2]uint64{{10, 15}}, blockInteractor.blocksCalls)
	assert.Equal(t, uint64(16), s.slot)
}

// A range with no block at all dispatches nothing, but the subscriber still
// moves past the whole range rather than listing it again.
func TestSolanaPollSlotSubscriber_HandleSlots_NoBlocksInRange_AdvancesPastRange(t *testing.T) {
	n := newPollNode(t, time.Hour)
	finalSlot := uint64(16)
	n.Subscription.FinalSlot = &finalSlot
	blockInteractor := &fakeBlockInteractor{slot: 15, blocks: []uint64{}}
	dispatcher := &fakeDispatcher{}
	s := newTestPollSubscriber(n, blockInteractor, dispatcher, nil, retry.NewCustomRetryer(), fastRetryConfiguration())
	s.slot = 10

	err := s.handleSlots(context.Background())

	require.NoError(t, err)
	assert.Empty(t, dispatcher.dispatched())
	assert.Equal(t, [][2]uint64{{10, 15}}, blockInteractor.blocksCalls)
	assert.Equal(t, uint64(16), s.slot)
}

// A GetBlocks failure dispatches nothing and leaves the slot unchanged, so
// the same range is listed again rather than skipped.
func TestSolanaPollSlotSubscriber_HandleSlots_GetBlocksError_StopsLoop(t *testing.T) {
	blocksErr := errors.New("get blocks rpc failed")
	dispatcher := &fakeDispatcher{}
	s := newTestPollSubscriber(newPollNode(t, time.Hour), &fakeBlockInteractor{slot: 15, blocksErr: blocksErr}, dispatcher, nil, retry.NewCustomRetryer(), fastRetryConfiguration())
	s.slot = 10

	done := make(chan error, 1)
	go func() { done <- s.handleSlots(context.Background()) }()

	select {
	case err := <-done:
		assert.ErrorIs(t, err, blocksErr)
	case <-time.After(time.Second):
		t.Fatal("handleSlots did not return after a GetBlocks error")
	}

	assert.Empty(t, dispatcher.dispatched())
	assert.Equal(t, uint64(10), s.slot)
}

// FinalSlot is never processed, so the listed range ends just before it even
// when the node is already past it.
func TestSolanaPollSlotSubscriber_HandleSlots_FinalSlot_ListsUpToFinalSlotMinusOne(t *testing.T) {
	n := newPollNode(t, time.Hour)
	finalSlot := uint64(13)
	n.Subscription.FinalSlot = &finalSlot
	blockInteractor := &fakeBlockInteractor{slot: 15}
	s := newTestPollSubscriber(n, blockInteractor, &fakeDispatcher{}, nil, retry.NewCustomRetryer(), fastRetryConfiguration())
	s.slot = 10

	err := s.handleSlots(context.Background())

	require.NoError(t, err)
	assert.Equal(t, [][2]uint64{{10, 12}}, blockInteractor.blocksCalls)
}

// A node further behind than MaxSlotRange catches up over several
// iterations, each listing at most MaxSlotRange slots, without waiting the
// poll interval in between.
func TestSolanaPollSlotSubscriber_HandleSlots_MaxSlotRange_ListsInContiguousRanges(t *testing.T) {
	n := newPollNodeWithMaxSlotRange(t, time.Hour, 3)
	finalSlot := uint64(18)
	n.Subscription.FinalSlot = &finalSlot
	blockInteractor := &fakeBlockInteractor{slot: 20, blocks: []uint64{10, 12, 13, 16, 17}}
	dispatcher := &fakeDispatcher{}
	s := newTestPollSubscriber(n, blockInteractor, dispatcher, nil, retry.NewCustomRetryer(), fastRetryConfiguration())
	s.slot = 10

	err := s.handleSlots(context.Background())

	require.NoError(t, err)
	assert.Equal(t, [][2]uint64{{10, 12}, {13, 15}, {16, 17}}, blockInteractor.blocksCalls)
	assert.Equal(t, []uint64{10, 12, 13, 16, 17}, dispatcher.dispatchedSlots())
	assert.Equal(t, uint64(18), s.slot)
}

func TestSolanaPollSlotSubscriber_HandleSlots_SlotAheadOfChain_WaitsThenStopsOnContextCancel(t *testing.T) {
	dispatcher := &fakeDispatcher{}
	s := newTestPollSubscriber(newPollNode(t, time.Hour), &fakeBlockInteractor{slot: 50}, dispatcher, nil, retry.NewCustomRetryer(), fastRetryConfiguration())
	s.slot = 100

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)

	done := make(chan error, 1)
	go func() { done <- s.handleSlots(ctx) }()

	select {
	case err := <-done:
		assert.ErrorIs(t, err, context.Canceled)
	case <-time.After(time.Second):
		t.Fatal("handleSlots did not stop on context cancellation while waiting for the chain to catch up")
	}

	assert.Empty(t, dispatcher.dispatched())
	assert.Equal(t, uint64(100), s.slot)
}

func TestSolanaPollSlotSubscriber_HandleSlots_BlockInteractorError_StopsLoop(t *testing.T) {
	dispatcher := &fakeDispatcher{}
	interactorErr := errors.New("rpc failed")
	s := newTestPollSubscriber(newPollNode(t, time.Hour), &fakeBlockInteractor{slotErr: interactorErr}, dispatcher, nil, retry.NewCustomRetryer(), fastRetryConfiguration())
	s.slot = 5

	done := make(chan error, 1)
	go func() { done <- s.handleSlots(context.Background()) }()

	select {
	case err := <-done:
		assert.ErrorIs(t, err, interactorErr)
	case <-time.After(time.Second):
		t.Fatal("handleSlots did not return after a block interactor error")
	}

	assert.Empty(t, dispatcher.dispatched())
	assert.Equal(t, uint64(5), s.slot)
}

func TestSolanaPollSlotSubscriber_HandleSlots_ContextAlreadyCanceled_ReturnsImmediately(t *testing.T) {
	dispatcher := &fakeDispatcher{}
	s := newTestPollSubscriber(newPollNode(t, time.Hour), &fakeBlockInteractor{}, dispatcher, nil, retry.NewCustomRetryer(), fastRetryConfiguration())
	s.slot = 5

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := s.handleSlots(ctx)

	assert.ErrorIs(t, err, context.Canceled)
	assert.Empty(t, dispatcher.dispatched())
	assert.Equal(t, uint64(5), s.slot)
}

func TestSolanaPollSlotSubscriber_Subscribe_RunsHandleSlotsAsynchronously(t *testing.T) {
	// A recording logger lets the test wait for the "Subscription stopped" log
	// that closes out Subscribe's goroutine, so it never outlives the test and
	// races the next test's use of the (unsynchronized) default logger global.
	logger := &recordingLogger{}
	logging.SetDefaultLogger(logger)
	t.Cleanup(func() { logging.SetDefaultLogger(logging.NewSlogLogger(slog.Default())) })

	dispatcher := &fakeDispatcher{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dispatcher.onDispatch = func(event.Event) { cancel() }

	s := newTestPollSubscriber(newPollNode(t, time.Hour), &fakeBlockInteractor{slot: 15}, dispatcher, nil, retry.NewCustomRetryer(), fastRetryConfiguration())
	s.slot = 10

	s.Subscribe(ctx)

	require.Eventually(t, func() bool { return logger.infoCount() >= 2 }, time.Second, 10*time.Millisecond,
		"handleSlots must log both its start and its stop before the goroutine ends")
	assert.NotEmpty(t, dispatcher.dispatchedSlots())
}

func TestSolanaPollSlotSubscriber_Subscribe_Panic_RestartsSubscription(t *testing.T) {
	logger := &recordingLogger{}
	logging.SetDefaultLogger(logger)
	t.Cleanup(func() { logging.SetDefaultLogger(logging.NewSlogLogger(slog.Default())) })
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	// startSlotCalculator is left nil: with slot == 0, handleSlots dereferences
	// it to fetch the start slot, panicking every time. Subscribe must recover
	// it and restart the subscription after MaxDelay (1s).
	s := newTestPollSubscriber(newPollNode(t, time.Hour), &fakeBlockInteractor{}, &fakeDispatcher{}, nil, retry.NewCustomRetryer(), fastRetryConfiguration())

	assert.NotPanics(t, func() {
		s.Subscribe(ctx)
		require.Eventually(t, func() bool { return logger.errorCount() >= 2 }, 3*time.Second, 10*time.Millisecond,
			"the panic must be recovered and logged on every restart")
	})
}

func TestSolanaPollSlotSubscriber_HandleSlots_FinalSlot_StopsBeforeDispatchingIt(t *testing.T) {
	n := newPollNode(t, time.Hour)
	finalSlot := uint64(13)
	n.Subscription.FinalSlot = &finalSlot
	dispatcher := &fakeDispatcher{}
	s := newTestPollSubscriber(n, &fakeBlockInteractor{slot: 15}, dispatcher, nil, retry.NewCustomRetryer(), fastRetryConfiguration())
	s.slot = 10

	err := s.handleSlots(context.Background())

	require.NoError(t, err)
	assert.Equal(t, []uint64{10, 11, 12}, dispatcher.dispatchedSlots())
	assert.Equal(t, uint64(13), s.slot)
}

func TestSolanaPollSlotSubscriber_HandleSlots_FinalSlot_AlreadyReached_DispatchesNothing(t *testing.T) {
	n := newPollNode(t, time.Hour)
	finalSlot := uint64(10)
	n.Subscription.FinalSlot = &finalSlot
	dispatcher := &fakeDispatcher{}
	s := newTestPollSubscriber(n, &fakeBlockInteractor{slot: 15}, dispatcher, nil, retry.NewCustomRetryer(), fastRetryConfiguration())
	s.slot = 10

	err := s.handleSlots(context.Background())

	require.NoError(t, err)
	assert.Empty(t, dispatcher.dispatched())
}

func TestSolanaPollSlotSubscriber_HandleSlots_FinalSlot_AlreadyPassed_DispatchesNothing(t *testing.T) {
	n := newPollNode(t, time.Hour)
	finalSlot := uint64(10)
	n.Subscription.FinalSlot = &finalSlot
	dispatcher := &fakeDispatcher{}
	s := newTestPollSubscriber(n, &fakeBlockInteractor{slot: 15}, dispatcher, nil, retry.NewCustomRetryer(), fastRetryConfiguration())
	s.slot = 12

	err := s.handleSlots(context.Background())

	require.NoError(t, err)
	assert.Empty(t, dispatcher.dispatched())
	assert.Equal(t, uint64(12), s.slot)
}

func TestSolanaPollSlotSubscriber_HandleSlots_FinalSlot_StartSlotPastIt_DispatchesNothing(t *testing.T) {
	n := newPollNode(t, time.Hour)
	finalSlot := uint64(400)
	n.Subscription.FinalSlot = &finalSlot
	store := &fakeLatestBlockStore{}
	calc := NewSolanaStartSlotCalculator(&node.Node{ID: uuid.New()}, &fakeBlockInteractor{slot: 500}, store)
	dispatcher := &fakeDispatcher{}
	s := newTestPollSubscriber(n, &fakeBlockInteractor{slot: 500}, dispatcher, calc, retry.NewCustomRetryer(), fastRetryConfiguration())

	err := s.handleSlots(context.Background())

	require.NoError(t, err)
	assert.Empty(t, dispatcher.dispatched())
	assert.Equal(t, uint64(500), s.slot)
}

func TestSolanaPollSlotSubscriber_HandleSlots_FinalSlot_StartSlotBeforeIt_BackfillsUpToIt(t *testing.T) {
	n := newPollNode(t, time.Hour)
	finalSlot := uint64(502)
	n.Subscription.FinalSlot = &finalSlot
	store := &fakeLatestBlockStore{}
	calc := NewSolanaStartSlotCalculator(&node.Node{ID: uuid.New()}, &fakeBlockInteractor{slot: 500}, store)
	dispatcher := &fakeDispatcher{}
	s := newTestPollSubscriber(n, &fakeBlockInteractor{slot: 600}, dispatcher, calc, retry.NewCustomRetryer(), fastRetryConfiguration())

	err := s.handleSlots(context.Background())

	require.NoError(t, err)
	assert.Equal(t, []uint64{500, 501}, dispatcher.dispatchedSlots())
}

// The final slot is checked before the context, so a backfill that is
// already done returns nil even with a canceled context.
func TestSolanaPollSlotSubscriber_HandleSlots_FinalSlot_TakesPrecedenceOverCanceledContext(t *testing.T) {
	n := newPollNode(t, time.Hour)
	finalSlot := uint64(10)
	n.Subscription.FinalSlot = &finalSlot
	s := newTestPollSubscriber(n, &fakeBlockInteractor{}, &fakeDispatcher{}, nil, retry.NewCustomRetryer(), fastRetryConfiguration())
	s.slot = 10

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	assert.NoError(t, s.handleSlots(ctx))
}

func TestSolanaPollSlotSubscriber_Run_ReturnsNilOnFinalSlot(t *testing.T) {
	n := newPollNode(t, time.Hour)
	finalSlot := uint64(12)
	n.Subscription.FinalSlot = &finalSlot
	dispatcher := &fakeDispatcher{}
	s := newTestPollSubscriber(n, &fakeBlockInteractor{slot: 15}, dispatcher, nil, retry.NewCustomRetryer(), fastRetryConfiguration())
	s.slot = 10

	err := s.Run(context.Background())

	require.NoError(t, err)
	assert.Equal(t, []uint64{10, 11}, dispatcher.dispatchedSlots())
}

func TestSolanaPollSlotSubscriber_Run_WithoutFinalSlot_ReturnsErrorWithoutDispatching(t *testing.T) {
	dispatcher := &fakeDispatcher{}
	s := newTestPollSubscriber(newPollNode(t, time.Hour), &fakeBlockInteractor{slot: 15}, dispatcher, nil, retry.NewCustomRetryer(), fastRetryConfiguration())
	s.slot = 10

	err := s.Run(context.Background())

	assert.EqualError(t, err, "cannot run subscription synchronously because FinalSlot is not defined")
	assert.Empty(t, dispatcher.dispatched())
	assert.Equal(t, uint64(10), s.slot)
}

func TestSolanaPollSlotSubscriber_Run_ReturnsContextError(t *testing.T) {
	n := newPollNode(t, time.Hour)
	finalSlot := uint64(100)
	n.Subscription.FinalSlot = &finalSlot
	dispatcher := &fakeDispatcher{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dispatcher.onDispatch = func(event.Event) { cancel() }
	s := newTestPollSubscriber(n, &fakeBlockInteractor{slot: 15}, dispatcher, nil, retry.NewCustomRetryer(), fastRetryConfiguration())
	s.slot = 10

	err := s.Run(ctx)

	assert.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, []uint64{10}, dispatcher.dispatchedSlots())
}

func TestSolanaPollSlotSubscriber_Run_ReturnsErrorAfterRetries(t *testing.T) {
	n := newPollNode(t, time.Hour)
	finalSlot := uint64(100)
	n.Subscription.FinalSlot = &finalSlot
	interactorErr := errors.New("rpc failed")
	dispatcher := &fakeDispatcher{}
	s := newTestPollSubscriber(n, &fakeBlockInteractor{slotErr: interactorErr}, dispatcher, nil, retry.NewCustomRetryer(), fastRetryConfiguration())
	s.slot = 5

	err := s.Run(context.Background())

	assert.ErrorIs(t, err, interactorErr)
	assert.Empty(t, dispatcher.dispatched())
}

func TestSolanaPollSlotSubscriber_Run_Panic_ReturnsPanicError(t *testing.T) {
	// startSlotCalculator is left nil: with slot == 0, handleSlots dereferences
	// it to fetch the start slot, panicking. Run, used by the backfill, doesn't
	// restart: it returns the panic as an error for its caller to retry.
	n := newPollNode(t, time.Hour)
	finalSlot := uint64(100)
	n.Subscription.FinalSlot = &finalSlot
	s := newTestPollSubscriber(n, &fakeBlockInteractor{}, &fakeDispatcher{}, nil, retry.NewCustomRetryer(), fastRetryConfiguration())

	var err error
	require.NotPanics(t, func() { err = s.Run(context.Background()) })

	var panicked panicinfo.PanicInfo
	assert.ErrorAs(t, err, &panicked)
}

// After a panic the subscription restarts from the slot it was on, so the slot
// being dispatched when it panicked is dispatched again rather than skipped.
func TestSolanaPollSlotSubscriber_RunRestartingOnPanic_RestartsFromTheSameSlot(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	dispatcher := &fakeDispatcher{onDispatch: func(event.Event) {
		calls++
		if calls == 1 {
			panic("dispatch exploded")
		}
		cancel()
	}}
	s := newTestPollSubscriber(newPollNode(t, time.Hour), &fakeBlockInteractor{slot: 15}, dispatcher, nil, retry.NewCustomRetryer(), fastRetryConfiguration())
	s.slot = 15

	s.runRestartingOnPanic(ctx)

	assert.Equal(t, []uint64{15, 15}, dispatcher.dispatchedSlots())
}

// recordingLogger is a hand-written test double for logging.Logger that
// counts Info/InfoWithCtx and Error/ErrorWithCtx calls.
type recordingLogger struct {
	mu     sync.Mutex
	infos  int
	errors int
}

func (l *recordingLogger) Debug(string, ...any) {}
func (l *recordingLogger) Info(string, ...any) {
	l.mu.Lock()
	l.infos++
	l.mu.Unlock()
}
func (l *recordingLogger) Warn(string, ...any) {}
func (l *recordingLogger) Error(string, ...any) {
	l.mu.Lock()
	l.errors++
	l.mu.Unlock()
}
func (l *recordingLogger) DebugWithCtx(context.Context, string, ...any) {}
func (l *recordingLogger) InfoWithCtx(context.Context, string, ...any) {
	l.mu.Lock()
	l.infos++
	l.mu.Unlock()
}
func (l *recordingLogger) WarnWithCtx(context.Context, string, ...any) {}
func (l *recordingLogger) ErrorWithCtx(context.Context, string, ...any) {
	l.mu.Lock()
	l.errors++
	l.mu.Unlock()
}

func (l *recordingLogger) infoCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.infos
}

func (l *recordingLogger) errorCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.errors
}
