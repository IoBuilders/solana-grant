//go:build test

package relay

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	appstore "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/store"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/trigger"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/eventstore"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/store"
)

// --- events ---

// stubEvent is the event the relay rebuilds from a stored payload.
type stubEvent struct {
	ID uuid.UUID `json:"id"`
}

func (e stubEvent) EventID() uuid.UUID  { return e.ID }
func (stubEvent) EventType() event.Type { return event.TypeBlock }
func (stubEvent) NodeID() uuid.UUID     { return uuid.Nil }

const stubEventType = "relay.stubEvent"

// --- dispatcher ---

// fakeDispatcher decodes stubEvent payloads and hands out the configured
// triggers, keyed by consumer type, for every event.
type fakeDispatcher struct {
	triggers map[string]trigger.Trigger
}

func (d *fakeDispatcher) Dispatch(context.Context, event.Event) error { return nil }
func (d *fakeDispatcher) AddTrigger(trigger.Trigger)                  {}

func (d *fakeDispatcher) EventTriggers(event.Event) map[string]trigger.Trigger {
	return d.triggers
}

func (d *fakeDispatcher) DecodeEvent(eventType string, payload []byte) (event.Event, error) {
	if eventType != stubEventType {
		return nil, errors.New("unknown event type: " + eventType)
	}
	var e stubEvent
	if err := json.Unmarshal(payload, &e); err != nil {
		return nil, err
	}
	return e, nil
}

// --- triggers ---

// fakeTrigger records every event and context it processes, and returns err,
// or panics with panicWith, or blocks until its context is done when block is
// set.
type fakeTrigger struct {
	mu        sync.Mutex
	err       error
	panicWith any
	block     bool
	events    []event.Event
	ctxs      []context.Context
}

func (f *fakeTrigger) Supports(event.Event) bool { return true }

func (f *fakeTrigger) Process(ctx context.Context, e event.Event) error {
	f.mu.Lock()
	f.events = append(f.events, e)
	f.ctxs = append(f.ctxs, ctx)
	f.mu.Unlock()
	if f.panicWith != nil {
		panic(f.panicWith)
	}
	if f.block {
		<-ctx.Done()
		return ctx.Err()
	}
	return f.err
}

func (f *fakeTrigger) processed() []event.Event {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]event.Event(nil), f.events...)
}

func (f *fakeTrigger) contexts() []context.Context {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]context.Context(nil), f.ctxs...)
}

// --- store ---

// fakeEventStoreStore records SaveEventConsumer calls and serves
// ClaimPendingEvents and UpdateStuckEventConsumers from configurable hooks.
type fakeEventStoreStore struct {
	mu               sync.Mutex
	consumerSaves    []eventstore.EventConsumer
	consumerSaveCtxs []context.Context
	consumerSaveErr  error

	claim       func(ctx context.Context, limit int) ([]eventstore.EventStore, error)
	claimLimits []int

	updateStuck  func(ctx context.Context, cutoff time.Time) (int64, error)
	stuckCutoffs []time.Time
}

func (s *fakeEventStoreStore) Save(context.Context, eventstore.EventStore) error { return nil }

func (s *fakeEventStoreStore) Supports(store.Type, reflect.Type) bool { return true }

func (s *fakeEventStoreStore) Get(context.Context, uuid.UUID) (eventstore.EventStore, error) {
	return eventstore.EventStore{}, errors.New("not used")
}

func (s *fakeEventStoreStore) SaveEventConsumer(ctx context.Context, c eventstore.EventConsumer) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.consumerSaves = append(s.consumerSaves, c)
	s.consumerSaveCtxs = append(s.consumerSaveCtxs, ctx)
	return s.consumerSaveErr
}

func (s *fakeEventStoreStore) ClaimPendingEvents(ctx context.Context, limit int) ([]eventstore.EventStore, error) {
	s.mu.Lock()
	s.claimLimits = append(s.claimLimits, limit)
	claim := s.claim
	s.mu.Unlock()
	if claim == nil {
		return nil, nil
	}
	return claim(ctx, limit)
}

func (s *fakeEventStoreStore) UpdateStuckEventConsumers(ctx context.Context, cutoff time.Time) (int64, error) {
	s.mu.Lock()
	s.stuckCutoffs = append(s.stuckCutoffs, cutoff)
	updateStuck := s.updateStuck
	s.mu.Unlock()
	if updateStuck == nil {
		return 0, nil
	}
	return updateStuck(ctx, cutoff)
}

func (s *fakeEventStoreStore) savedConsumers() []eventstore.EventConsumer {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]eventstore.EventConsumer(nil), s.consumerSaves...)
}

func (s *fakeEventStoreStore) savedConsumerCtxs() []context.Context {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]context.Context(nil), s.consumerSaveCtxs...)
}

func (s *fakeEventStoreStore) claimCalls() []int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]int(nil), s.claimLimits...)
}

func (s *fakeEventStoreStore) stuckCalls() []time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]time.Time(nil), s.stuckCutoffs...)
}

var _ appstore.EventStoreStore = (*fakeEventStoreStore)(nil)

// --- relay ---

// fakeRelay records the batches it is handed and returns err.
type fakeRelay struct {
	mu      sync.Mutex
	batches [][]eventstore.EventStore
	err     error
}

func (r *fakeRelay) Relay(_ context.Context, events *[]eventstore.EventStore) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.batches = append(r.batches, append([]eventstore.EventStore(nil), *events...))
	return r.err
}

func (r *fakeRelay) Wait() {}

func (r *fakeRelay) relayed() [][]eventstore.EventStore {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([][]eventstore.EventStore(nil), r.batches...)
}

var _ Relay = (*fakeRelay)(nil)

// --- fixtures ---

// storedEvent builds a stored stubEvent whose consumers are of the given
// types, all in PROCESSING as ClaimPendingEvents hands them out.
func storedEvent(t *testing.T, consumerTypes ...string) (stubEvent, eventstore.EventStore) {
	t.Helper()
	e := stubEvent{ID: uuid.New()}
	payload, err := json.Marshal(e)
	require.NoError(t, err)
	consumers := make([]eventstore.EventConsumer, 0, len(consumerTypes))
	for _, ct := range consumerTypes {
		c, err := eventstore.NewEventConsumer(uuid.New(), ct, string(eventstore.Processing))
		require.NoError(t, err)
		consumers = append(consumers, c)
	}
	es, err := eventstore.NewEventStore(e.ID, stubEventType, payload, consumers, "", eventstore.Memory)
	require.NoError(t, err)
	return e, es
}

// savedByType indexes the consumers saved by the relay by their type.
func savedByType(consumers []eventstore.EventConsumer) map[string]eventstore.EventConsumer {
	out := make(map[string]eventstore.EventConsumer, len(consumers))
	for _, c := range consumers {
		out[c.Type] = c
	}
	return out
}
