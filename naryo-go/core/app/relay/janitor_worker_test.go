//go:build test

package relay

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestJanitorWorker_RecoverStuckEventConsumers(t *testing.T) {
	t.Run("ResetsConsumersOlderThanThreshold", func(t *testing.T) {
		s := &fakeEventStoreStore{updateStuck: func(context.Context, time.Time) (int64, error) { return 3, nil }}
		j := NewJanitorWorker(s, time.Second, 5*time.Minute)
		before := time.Now()

		require.NoError(t, j.recoverStuckEventConsumers(context.Background()))

		cutoffs := s.stuckCalls()
		require.Len(t, cutoffs, 1)
		assert.WithinDuration(t, before.Add(-5*time.Minute), cutoffs[0], time.Second, "the cutoff is now minus the threshold")
	})

	t.Run("StoreErrorIsReturned", func(t *testing.T) {
		storeErr := errors.New("db down")
		s := &fakeEventStoreStore{updateStuck: func(context.Context, time.Time) (int64, error) { return 0, storeErr }}
		j := NewJanitorWorker(s, time.Second, time.Minute)

		assert.ErrorIs(t, j.recoverStuckEventConsumers(context.Background()), storeErr)
	})
}

func TestJanitorWorker_Start(t *testing.T) {
	t.Run("RecoversOnEveryTickUntilCancelled", func(t *testing.T) {
		s := &fakeEventStoreStore{}
		j := NewJanitorWorker(s, time.Millisecond, time.Minute)
		ctx, cancel := context.WithCancel(context.Background())

		j.Start(ctx)

		require.Eventually(t, func() bool { return len(s.stuckCalls()) >= 2 }, time.Second, time.Millisecond)
		cancel()
		require.Eventually(t, func() bool { return !j.running.Load() }, time.Second, time.Millisecond,
			"the worker is marked as stopped once its context is done")
		// Once stopped, no further ticks are handled.
		calls := len(s.stuckCalls())
		time.Sleep(20 * time.Millisecond)
		assert.Equal(t, calls, len(s.stuckCalls()))
	})

	// Neither a store error nor a panic stops the janitor.
	t.Run("KeepsRunningAfterErrorAndPanic", func(t *testing.T) {
		calls := 0
		s := &fakeEventStoreStore{updateStuck: func(context.Context, time.Time) (int64, error) {
			calls++
			switch calls {
			case 1:
				return 0, errors.New("db down")
			case 2:
				panic("boom")
			}
			return 0, nil
		}}
		j := NewJanitorWorker(s, time.Millisecond, time.Minute)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		j.Start(ctx)

		require.Eventually(t, func() bool { return len(s.stuckCalls()) >= 3 }, time.Second, time.Millisecond)
	})

	t.Run("SecondStartWhileRunningIsIgnored", func(t *testing.T) {
		// The first reset blocks until released, so a second polling loop would
		// show up as a second reset while the first is still blocked.
		release := make(chan struct{})
		s := &fakeEventStoreStore{updateStuck: func(ctx context.Context, _ time.Time) (int64, error) {
			select {
			case <-release:
			case <-ctx.Done():
			}
			return 0, nil
		}}
		j := NewJanitorWorker(s, time.Millisecond, time.Minute)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		j.Start(ctx)
		require.Eventually(t, func() bool { return len(s.stuckCalls()) == 1 }, time.Second, time.Millisecond)

		j.Start(ctx)
		j.Start(ctx)
		time.Sleep(20 * time.Millisecond)

		assert.Len(t, s.stuckCalls(), 1, "an ignored Start does not start a second polling loop")
		assert.True(t, j.running.Load(), "an ignored Start must not mark the running worker as stopped")
		close(release)
	})

	t.Run("CanBeStartedAgainAfterStopping", func(t *testing.T) {
		s := &fakeEventStoreStore{}
		j := NewJanitorWorker(s, time.Millisecond, time.Minute)
		ctx, cancel := context.WithCancel(context.Background())
		j.Start(ctx)
		require.Eventually(t, func() bool { return len(s.stuckCalls()) >= 1 }, time.Second, time.Millisecond)
		cancel()
		require.Eventually(t, func() bool { return !j.running.Load() }, time.Second, time.Millisecond)
		calls := len(s.stuckCalls())

		ctx2, cancel2 := context.WithCancel(context.Background())
		defer cancel2()
		j.Start(ctx2)

		require.Eventually(t, func() bool { return len(s.stuckCalls()) > calls }, time.Second, time.Millisecond)
	})
}
