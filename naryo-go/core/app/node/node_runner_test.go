//go:build test

package node

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/trigger"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/node"
)

// --- stubs ---

// fakeSubscriber is a hand-written test double for subscription.Subscriber
// that records how many times Subscribe was called and the context it was
// last called with, so tests can assert Run/Stop wiring without a real
// subscription loop.
type fakeSubscriber struct {
	mu    sync.Mutex
	calls int
	ctx   context.Context
}

func (s *fakeSubscriber) Subscribe(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	s.ctx = ctx
}

func (s *fakeSubscriber) subscribeCalls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

func (s *fakeSubscriber) subscribedCtx() context.Context {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ctx
}

// fakeDispatcher is a hand-written test double for dispatch.Dispatcher; it
// only needs to satisfy the interface here, its behavior is never exercised.
type fakeDispatcher struct{}

func (d *fakeDispatcher) Dispatch(context.Context, event.Event) error { return nil }
func (d *fakeDispatcher) AddTrigger(trigger.Trigger)                  {}

// EventTriggers and DecodeEvent are not used by these tests.
func (d *fakeDispatcher) EventTriggers(event.Event) map[string]trigger.Trigger { return nil }
func (d *fakeDispatcher) DecodeEvent(eventType string, _ []byte) (event.Event, error) {
	return nil, errors.New("fakeDispatcher: DecodeEvent not supported: " + eventType)
}

// --- tests ---

func TestDefaultNodeRunner_NewDefaultNodeRunner(t *testing.T) {
	n := &node.Node{ID: uuid.New()}
	subscriber := &fakeSubscriber{}
	dispatcher := &fakeDispatcher{}
	eventStoreStore := newFakeEventStoreStore()

	r := NewDefaultNodeRunner(n, subscriber, dispatcher, eventStoreStore, nil, nil)

	assert.Same(t, n, r.GetNode())
	assert.Same(t, subscriber, r.GetSusbcriber())
	assert.Same(t, dispatcher, r.GetDispatcher())
	assert.Same(t, eventStoreStore, r.eventStoreStore)
	assert.False(t, r.IsRunning())
}

func TestDefaultNodeRunner_Run_SubscribesAndMarksRunning(t *testing.T) {
	subscriber := &fakeSubscriber{}
	r := NewDefaultNodeRunner(&node.Node{ID: uuid.New()}, subscriber, &fakeDispatcher{}, newFakeEventStoreStore(), nil, nil)

	err := r.Run(context.Background())

	require.NoError(t, err)
	assert.True(t, r.IsRunning())
	assert.Equal(t, 1, subscriber.subscribeCalls())
}

func TestDefaultNodeRunner_Run_AlreadyRunning_DoesNotResubscribe(t *testing.T) {
	subscriber := &fakeSubscriber{}
	r := NewDefaultNodeRunner(&node.Node{ID: uuid.New()}, subscriber, &fakeDispatcher{}, newFakeEventStoreStore(), nil, nil)
	require.NoError(t, r.Run(context.Background()))

	err := r.Run(context.Background())

	require.NoError(t, err)
	assert.True(t, r.IsRunning())
	assert.Equal(t, 1, subscriber.subscribeCalls())
}

func TestDefaultNodeRunner_Stop_CancelsSubscriberContextAndMarksNotRunning(t *testing.T) {
	subscriber := &fakeSubscriber{}
	r := NewDefaultNodeRunner(&node.Node{ID: uuid.New()}, subscriber, &fakeDispatcher{}, newFakeEventStoreStore(), nil, nil)
	require.NoError(t, r.Run(context.Background()))

	err := r.Stop(context.Background())

	require.NoError(t, err)
	assert.False(t, r.IsRunning())
	require.NotNil(t, subscriber.subscribedCtx())
	assert.ErrorIs(t, subscriber.subscribedCtx().Err(), context.Canceled)
}

func TestDefaultNodeRunner_Stop_NotRunning_IsNoop(t *testing.T) {
	subscriber := &fakeSubscriber{}
	r := NewDefaultNodeRunner(&node.Node{ID: uuid.New()}, subscriber, &fakeDispatcher{}, newFakeEventStoreStore(), nil, nil)

	err := r.Stop(context.Background())

	require.NoError(t, err)
	assert.False(t, r.IsRunning())
	assert.Equal(t, 0, subscriber.subscribeCalls())
}

func TestDefaultNodeRunner_RunStopRun_ResubscribesWithFreshContext(t *testing.T) {
	subscriber := &fakeSubscriber{}
	r := NewDefaultNodeRunner(&node.Node{ID: uuid.New()}, subscriber, &fakeDispatcher{}, newFakeEventStoreStore(), nil, nil)
	require.NoError(t, r.Run(context.Background()))
	require.NoError(t, r.Stop(context.Background()))

	err := r.Run(context.Background())

	require.NoError(t, err)
	assert.True(t, r.IsRunning())
	assert.Equal(t, 2, subscriber.subscribeCalls())
	assert.NoError(t, subscriber.subscribedCtx().Err())
}

// asyncNode is a node whose subscription processes events asynchronously, with
// an event store and a janitor that both poll every millisecond.
func asyncNode() *node.Node {
	return &node.Node{
		ID:           uuid.New(),
		Subscription: node.SubscriptionConfiguration{AsyncProcessing: true},
		EventStore:   &node.EventStore{Interval: time.Millisecond, BatchSize: 10},
		Janitor:      &node.Janitor{Threshold: time.Minute, Interval: time.Millisecond},
	}
}

func TestDefaultNodeRunner_Run_AsyncProcessing_StartsEventStoreAndJanitorWorkers(t *testing.T) {
	eventStoreStore := newFakeEventStoreStore()
	r := NewDefaultNodeRunner(asyncNode(), &fakeSubscriber{}, &fakeDispatcher{}, eventStoreStore, nil, nil)

	require.NoError(t, r.Run(context.Background()))
	t.Cleanup(func() { _ = r.Stop(context.Background()) })

	require.Eventually(t, func() bool { return eventStoreStore.claimCalls() >= 2 },
		time.Second, time.Millisecond, "the event store worker claims pending events")
	require.Eventually(t, func() bool { return eventStoreStore.stuckClearCalls() >= 2 },
		time.Second, time.Millisecond, "the janitor worker resets stuck consumers")
}

func TestDefaultNodeRunner_Stop_AsyncProcessing_StopsEventStoreAndJanitorWorkers(t *testing.T) {
	eventStoreStore := newFakeEventStoreStore()
	r := NewDefaultNodeRunner(asyncNode(), &fakeSubscriber{}, &fakeDispatcher{}, eventStoreStore, nil, nil)
	require.NoError(t, r.Run(context.Background()))
	require.Eventually(t, func() bool {
		return eventStoreStore.claimCalls() >= 1 && eventStoreStore.stuckClearCalls() >= 1
	}, time.Second, time.Millisecond)

	require.NoError(t, r.Stop(context.Background()))

	// A tick already in flight may still land, so let it settle before
	// checking that the counts stop growing.
	time.Sleep(20 * time.Millisecond)
	claims, stuckClears := eventStoreStore.claimCalls(), eventStoreStore.stuckClearCalls()
	time.Sleep(20 * time.Millisecond)
	assert.Equal(t, claims, eventStoreStore.claimCalls(), "the event store worker stops polling")
	assert.Equal(t, stuckClears, eventStoreStore.stuckClearCalls(), "the janitor worker stops polling")
}

func TestDefaultNodeRunner_Run_SyncProcessing_StartsNoWorkers(t *testing.T) {
	eventStoreStore := newFakeEventStoreStore()
	r := NewDefaultNodeRunner(&node.Node{ID: uuid.New()}, &fakeSubscriber{}, &fakeDispatcher{}, eventStoreStore, nil, nil)

	require.NoError(t, r.Run(context.Background()))
	t.Cleanup(func() { _ = r.Stop(context.Background()) })

	time.Sleep(20 * time.Millisecond)
	assert.Zero(t, eventStoreStore.claimCalls(), "no event store worker for a synchronous node")
	assert.Zero(t, eventStoreStore.stuckClearCalls(), "no janitor worker for a synchronous node")
}
