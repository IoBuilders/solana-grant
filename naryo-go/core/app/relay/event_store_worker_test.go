//go:build test

package relay

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/eventstore"
)

func TestStoreWorker_ProcessBatch(t *testing.T) {
	t.Run("RelaysClaimedEvents", func(t *testing.T) {
		_, first := storedEvent(t, firstConsumer)
		_, second := storedEvent(t, firstConsumer)
		s := &fakeEventStoreStore{claim: func(context.Context, int) ([]eventstore.EventStore, error) {
			return []eventstore.EventStore{first, second}, nil
		}}
		r := &fakeRelay{}
		w := NewStoreWorker(time.Second, 10, s, r)

		require.NoError(t, w.processBatch(context.Background()))

		assert.Equal(t, []int{10}, s.claimCalls(), "claims at most batchSize events")
		assert.Equal(t, [][]eventstore.EventStore{{first, second}}, r.relayed())
	})

	t.Run("NothingClaimedRelaysNothing", func(t *testing.T) {
		r := &fakeRelay{}
		w := NewStoreWorker(time.Second, 10, &fakeEventStoreStore{}, r)

		require.NoError(t, w.processBatch(context.Background()))

		assert.Empty(t, r.relayed())
	})

	t.Run("ClaimErrorIsReturned", func(t *testing.T) {
		claimErr := errors.New("db down")
		s := &fakeEventStoreStore{claim: func(context.Context, int) ([]eventstore.EventStore, error) {
			return nil, claimErr
		}}
		r := &fakeRelay{}
		w := NewStoreWorker(time.Second, 10, s, r)

		require.ErrorIs(t, w.processBatch(context.Background()), claimErr)
		assert.Empty(t, r.relayed())
	})

	t.Run("RelayErrorIsReturned", func(t *testing.T) {
		_, es := storedEvent(t, firstConsumer)
		s := &fakeEventStoreStore{claim: func(context.Context, int) ([]eventstore.EventStore, error) {
			return []eventstore.EventStore{es}, nil
		}}
		r := &fakeRelay{err: errors.New("bad payload")}
		w := NewStoreWorker(time.Second, 10, s, r)

		require.ErrorIs(t, w.processBatch(context.Background()), r.err)
	})
}

func TestStoreWorker_Start(t *testing.T) {
	t.Run("ClaimsOnEveryTickUntilCancelled", func(t *testing.T) {
		s := &fakeEventStoreStore{}
		w := NewStoreWorker(time.Millisecond, 5, s, &fakeRelay{})
		ctx, cancel := context.WithCancel(context.Background())

		w.Start(ctx)

		require.Eventually(t, func() bool { return len(s.claimCalls()) >= 2 }, time.Second, time.Millisecond)
		cancel()
		require.Eventually(t, func() bool { return !w.running.Load() }, time.Second, time.Millisecond,
			"the worker is marked as stopped once its context is done")
		// Once stopped, no further ticks are handled.
		calls := len(s.claimCalls())
		time.Sleep(20 * time.Millisecond)
		assert.Equal(t, calls, len(s.claimCalls()))
	})

	// Neither a failing batch nor a panicking one stops the worker.
	t.Run("KeepsRunningAfterErrorAndPanic", func(t *testing.T) {
		var calls atomic.Int32
		s := &fakeEventStoreStore{claim: func(context.Context, int) ([]eventstore.EventStore, error) {
			switch calls.Add(1) {
			case 1:
				return nil, errors.New("db down")
			case 2:
				panic("boom")
			}
			return nil, nil
		}}
		w := NewStoreWorker(time.Millisecond, 5, s, &fakeRelay{})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		w.Start(ctx)

		require.Eventually(t, func() bool { return len(s.claimCalls()) >= 3 }, time.Second, time.Millisecond)
		assert.True(t, w.running.Load())
	})

	t.Run("SecondStartWhileRunningIsIgnored", func(t *testing.T) {
		// The first claim blocks until released, so a second polling loop would
		// show up as a second claim while the first is still blocked.
		release := make(chan struct{})
		s := &fakeEventStoreStore{claim: func(ctx context.Context, _ int) ([]eventstore.EventStore, error) {
			select {
			case <-release:
			case <-ctx.Done():
			}
			return nil, nil
		}}
		w := NewStoreWorker(time.Millisecond, 5, s, &fakeRelay{})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		w.Start(ctx)
		require.Eventually(t, func() bool { return len(s.claimCalls()) == 1 }, time.Second, time.Millisecond)

		w.Start(ctx)
		w.Start(ctx)
		time.Sleep(20 * time.Millisecond)

		assert.Len(t, s.claimCalls(), 1, "an ignored Start does not start a second polling loop")
		assert.True(t, w.running.Load(), "an ignored Start must not mark the running worker as stopped")
		close(release)
	})

	t.Run("CanBeStartedAgainAfterStopping", func(t *testing.T) {
		s := &fakeEventStoreStore{}
		w := NewStoreWorker(time.Millisecond, 5, s, &fakeRelay{})
		ctx, cancel := context.WithCancel(context.Background())
		w.Start(ctx)
		require.Eventually(t, func() bool { return len(s.claimCalls()) >= 1 }, time.Second, time.Millisecond)
		cancel()
		require.Eventually(t, func() bool { return !w.running.Load() }, time.Second, time.Millisecond)
		calls := len(s.claimCalls())

		ctx2, cancel2 := context.WithCancel(context.Background())
		defer cancel2()
		w.Start(ctx2)

		require.Eventually(t, func() bool { return len(s.claimCalls()) > calls }, time.Second, time.Millisecond)
	})
}
