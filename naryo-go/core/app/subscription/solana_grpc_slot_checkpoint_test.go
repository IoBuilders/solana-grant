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

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/logging"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/retry"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/block"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/node"
)

// --- stubs ---

func grpcNodeWithCheckpointInterval(t *testing.T, interval time.Duration) *node.Node {
	t.Helper()
	endpoint, err := common.NewConnectionEndpointFromURL("http://localhost:10000")
	require.NoError(t, err)
	connection, err := common.NewHttpConnection(endpoint, common.DefaultRetryConfiguration(), nil)
	require.NoError(t, err)
	grpc, err := node.NewGrpcTransactionSubscriptionMethodConfiguration("token", 10, 0, interval)
	require.NoError(t, err)
	subscription, err := node.NewSubscriptionConfiguration(grpc, 0, false)
	require.NoError(t, err)
	// A CONFIRMED GRPC node requires a backfill RPC.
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

func captureWarnings(t *testing.T) *warnCapturingLogger {
	t.Helper()
	logger := &warnCapturingLogger{}
	logging.SetDefaultLogger(logger)
	t.Cleanup(func() { logging.SetDefaultLogger(logging.NewSlogLogger(slog.Default())) })
	return logger
}

func slotUpdate(slot uint64) block.SolanaSubscriptionSlot {
	return block.SolanaSubscriptionSlot{Slot: slot}
}

// --- checkpoint ---

const testCheckpointTimeout = time.Minute

// behind is the slot the checkpoint persists for a reached slot on a
// CONFIRMED node.
func behind(reached uint64) uint64 {
	return reached - streamOrderMargin
}

func newTestCheckpoint(t *testing.T, commitment common.Commitment) (*solanaGrpcSlotCheckpoint, *fakeLatestBlockStore) {
	t.Helper()
	n := &node.Node{ID: uuid.New(), Name: "node-a", Commitment: commitment}
	latestBlockStore := &fakeLatestBlockStore{}
	return newSolanaGrpcSlotCheckpoint(n, latestBlockStore, testCheckpointTimeout), latestBlockStore
}

func TestSolanaGrpcSlotCheckpoint(t *testing.T) {
	ctx := context.Background()

	t.Run("NothingReachedWritesNothing", func(t *testing.T) {
		c, latestBlockStore := newTestCheckpoint(t, common.CommitmentConfirmed)
		c.start()

		c.tick(ctx)
		c.flush(ctx)

		assert.Empty(t, latestBlockStore.advancedSlots())
	})

	t.Run("TickPersistsTheHighestReachedSlot", func(t *testing.T) {
		c, latestBlockStore := newTestCheckpoint(t, common.CommitmentConfirmed)
		c.start()
		c.reach(100)
		c.reach(90)

		c.tick(ctx)

		assert.Equal(t, []uint64{behind(100)}, latestBlockStore.advancedSlots())
	})

	t.Run("UnchangedSlotIsWrittenOnce", func(t *testing.T) {
		c, latestBlockStore := newTestCheckpoint(t, common.CommitmentConfirmed)
		c.start()
		c.reach(100)

		c.tick(ctx)
		c.tick(ctx)
		c.reach(101)
		c.tick(ctx)

		assert.Equal(t, []uint64{behind(100), behind(101)}, latestBlockStore.advancedSlots())
	})

	t.Run("UnconfirmedAlsoKeepsTheForkMargin", func(t *testing.T) {
		c, latestBlockStore := newTestCheckpoint(t, common.CommitmentUnconfirmed)
		c.start()
		c.reach(streamOrderMargin + common.SolanaProcessedForkDepth - 1)
		c.tick(ctx)
		assert.Empty(t, latestBlockStore.advancedSlots(), "no slot is safe yet")

		c.reach(100)
		c.tick(ctx)

		assert.Equal(t, []uint64{100 - streamOrderMargin - common.SolanaProcessedForkDepth}, latestBlockStore.advancedSlots())
	})

	t.Run("HeldTransactionCapsTheSlot", func(t *testing.T) {
		c, latestBlockStore := newTestCheckpoint(t, common.CommitmentConfirmed)
		c.start()
		c.reach(300)
		c.hold(200)

		c.flush(ctx)
		c.release()
		c.tick(ctx)

		assert.Equal(t, []uint64{199, behind(300)}, latestBlockStore.advancedSlots(), "a failed dispatch at 200 leaves the latest slot before it")
	})

	t.Run("HeldSlotZeroWritesNothing", func(t *testing.T) {
		c, latestBlockStore := newTestCheckpoint(t, common.CommitmentConfirmed)
		c.start()
		c.reach(300)
		c.hold(0)

		c.flush(ctx)

		assert.Empty(t, latestBlockStore.advancedSlots())
	})

	t.Run("FailedWritesAreRetriedOnTheNextTick", func(t *testing.T) {
		c, latestBlockStore := newTestCheckpoint(t, common.CommitmentConfirmed)
		c.start()
		c.reach(100)

		latestBlockStore.advanceErr = errors.New("store down")
		assert.NotPanics(t, func() { c.tick(ctx) })
		latestBlockStore.advanceErr = nil
		c.tick(ctx)

		assert.Equal(t, []uint64{behind(100)}, latestBlockStore.advancedSlots())
	})

	t.Run("CanceledContextSkipsTheTick", func(t *testing.T) {
		c, latestBlockStore := newTestCheckpoint(t, common.CommitmentConfirmed)
		c.start()
		c.reach(100)
		canceled, cancel := context.WithCancel(ctx)
		cancel()

		c.tick(canceled)

		assert.Empty(t, latestBlockStore.advancedSlots())
	})

	t.Run("TickHasADeadline", func(t *testing.T) {
		c, latestBlockStore := newTestCheckpoint(t, common.CommitmentConfirmed)
		c.start()
		c.reach(100)
		before := time.Now()

		c.tick(ctx)

		deadline, ok := latestBlockStore.advanceCtx.Deadline()
		require.True(t, ok, "the write is bounded by the checkpoint timeout")
		assert.WithinDuration(t, before.Add(testCheckpointTimeout), deadline, 5*time.Second)
	})

	t.Run("FlushWritesEvenAfterCancel", func(t *testing.T) {
		c, latestBlockStore := newTestCheckpoint(t, common.CommitmentConfirmed)
		c.start()
		c.reach(100)
		canceled, cancel := context.WithCancel(ctx)
		cancel()

		c.flush(canceled)

		assert.Equal(t, []uint64{behind(100)}, latestBlockStore.advancedSlots())
		deadline, ok := latestBlockStore.advanceCtx.Deadline()
		require.True(t, ok)
		assert.WithinDuration(t, time.Now().Add(flushTimeout), deadline, 5*time.Second)
	})

	t.Run("StartResetsTheStreamState", func(t *testing.T) {
		c, latestBlockStore := newTestCheckpoint(t, common.CommitmentConfirmed)
		c.start()
		c.reach(100)
		c.tick(ctx)
		c.hold(50)

		c.start()
		c.tick(ctx)
		c.reach(100)
		c.tick(ctx)

		assert.Equal(t, []uint64{behind(100), behind(100)}, latestBlockStore.advancedSlots(), "a new stream persists again what it reaches")
	})

	t.Run("Passed", func(t *testing.T) {
		c, _ := newTestCheckpoint(t, common.CommitmentConfirmed)
		c.start()
		assert.False(t, c.passed(1), "nothing reached yet")

		c.reach(100)

		assert.True(t, c.passed(99))
		assert.False(t, c.passed(100))
		assert.False(t, c.passed(101))
	})
}

// --- stream ---

func newCheckpointedSubscriber(t *testing.T, interval time.Duration, inter *fakeTransactionInteractor, dispatcher *fakeDispatcher, latestBlockStore *fakeLatestBlockStore) *SolanaGrpcTransactionSubscriber {
	t.Helper()
	n := grpcNodeWithCheckpointInterval(t, interval)
	inter.firstAvailable = []*uint64{slotPtr(100)}
	return newTestGrpcSubscriberWithStore(n, inter, dispatcher, singleFilter(n), NewSolanaStartSlotCalculator(n, nil, latestBlockStore), nil, latestBlockStore, retry.NewCustomRetryer(), retryConfiguration(3))
}

// runProcessStream runs s.processStream on sub as the single attempt of a
// retryer, the only way to get a retry.Attempt.
func runProcessStream(ctx context.Context, s *SolanaGrpcTransactionSubscriber, sub subscription) error {
	_, err := retry.NewCustomRetryer().Execute(ctx, retry.FromRetryConfiguration(retryConfiguration(1), nil, nil, retry.WithMaxAttempts(1)),
		func(ctx context.Context, attempt retry.Attempt) (any, error) {
			return nil, s.processStream(ctx, attempt, sub.txs, sub.errs)
		})
	return err
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_QuietStream_AdvancesLatestSlot(t *testing.T) {
	sub := newSubscription(2)
	sub.txs <- slotUpdate(200)
	sub.txs <- slotUpdate(201)
	inter := newFakeTransactionInteractor(sub)
	latestBlockStore := &fakeLatestBlockStore{latestSlot: 150}
	s := newCheckpointedSubscriber(t, 10*time.Millisecond, inter, &fakeDispatcher{}, latestBlockStore)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.Subscribe(ctx)

	require.Eventually(t, func() bool { return len(latestBlockStore.advancedSlots()) > 0 }, grpcWaitTimeout, 5*time.Millisecond)
	cancel()
	inter.waitClosed(t)
	assert.Equal(t, behind(201), latestBlockStore.advancedSlots()[0])
	assert.Equal(t, slotPtr(150), inter.slots[0], "the stream replayed from the persisted slot")
}

func TestSolanaGrpcTransactionSubscriber_ProcessStream_StreamError_FlushesAndStopsTheCheckpoint(t *testing.T) {
	inter := newFakeTransactionInteractor()
	latestBlockStore := &fakeLatestBlockStore{}
	s := newCheckpointedSubscriber(t, time.Hour, inter, &fakeDispatcher{}, latestBlockStore)
	sub := newSubscription(2)
	sub.txs <- slotUpdate(300)

	done := make(chan error, 1)
	go func() {
		done <- runProcessStream(context.Background(), s, sub)
	}()
	require.Eventually(t, func() bool { return len(sub.txs) == 0 }, grpcWaitTimeout, time.Millisecond)

	streamErr := errors.New("stream unavailable")
	sub.errs <- streamErr
	select {
	case err := <-done:
		require.ErrorIs(t, err, streamErr)
	case <-time.After(grpcWaitTimeout):
		t.Fatal("processStream did not end on the stream error")
	}
	assert.Equal(t, []uint64{behind(300)}, latestBlockStore.advancedSlots(), "the reached slot is flushed when the stream ends")
	s.checkpoint.reach(400)
	time.Sleep(20 * time.Millisecond)
	assert.Equal(t, []uint64{behind(300)}, latestBlockStore.advancedSlots(), "no checkpoint once the stream has ended")
}

func TestSolanaGrpcTransactionSubscriber_ProcessStream_Shutdown_FlushesTheReachedSlot(t *testing.T) {
	inter := newFakeTransactionInteractor()
	latestBlockStore := &fakeLatestBlockStore{}
	s := newCheckpointedSubscriber(t, time.Hour, inter, &fakeDispatcher{}, latestBlockStore)
	sub := newSubscription(1)
	sub.txs <- slotUpdate(300)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- runProcessStream(ctx, s, sub)
	}()
	require.Eventually(t, func() bool { return len(sub.txs) == 0 }, grpcWaitTimeout, time.Millisecond)
	cancel()

	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(grpcWaitTimeout):
		t.Fatal("processStream did not end on cancel")
	}
	assert.Equal(t, []uint64{behind(300)}, latestBlockStore.advancedSlots())
}

func TestSolanaGrpcTransactionSubscriber_Subscribe_SyncDispatchError_ResumesBeforeTheFailedTransaction(t *testing.T) {
	first, second := newSubscription(3), newSubscription(1)
	// Out of order, as Helius can be when a replay starts near the tip: a
	// later slot update arrives before the failing transaction
	first.txs <- slotUpdate(300)
	first.txs <- subscriptionTx(200, "sig-200")
	first.txs <- slotUpdate(301)
	inter := newFakeTransactionInteractor(first, second)
	latestBlockStore := &fakeLatestBlockStore{latestSlot: 150}
	var once sync.Once
	dispatcher := &fakeDispatcher{dispatchErr: func(event.Event) error {
		var err error
		once.Do(func() { err = errors.New("trigger failed") })
		return err
	}}
	s := newCheckpointedSubscriber(t, time.Hour, inter, dispatcher, latestBlockStore)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.Subscribe(ctx)

	require.Eventually(t, func() bool { return inter.getCalls() == 2 }, grpcWaitTimeout, 5*time.Millisecond)
	cancel()
	inter.waitClosed(t)
	assert.Equal(t, []uint64{199}, latestBlockStore.advancedSlots(), "the latest slot stays before the failed transaction")
	assert.Equal(t, slotPtr(199), inter.slots[1], "the stream restarts before the failed transaction")
}

func TestSolanaGrpcTransactionSubscriber_HandleUpdate_TransactionAfterLaterSlot_LogsWarning(t *testing.T) {
	logger := captureWarnings(t)
	dispatcher := &fakeDispatcher{}
	s := newCheckpointedSubscriber(t, time.Hour, newFakeTransactionInteractor(), dispatcher, &fakeLatestBlockStore{})
	s.checkpoint.start()

	require.NoError(t, s.handleUpdate(context.Background(), slotUpdate(200)))
	const warning = "Transaction received after a later slot update"
	require.NoError(t, s.handleUpdate(context.Background(), subscriptionTx(200, "sig-200")))
	assert.False(t, logger.hasWarn(warning), "a transaction of the reached slot is in order")

	require.NoError(t, s.handleUpdate(context.Background(), subscriptionTx(199, "sig-199")))

	assert.True(t, logger.hasWarn(warning))
	assert.Equal(t, []string{"sig-200", "sig-199"}, dispatchedSignatures(dispatcher), "it is still dispatched")
}
