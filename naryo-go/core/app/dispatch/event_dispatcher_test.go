//go:build test

package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/db"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/logging"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/trigger"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/eventstore"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/store"
)

// --- stubs ---

// stubEvent has a stable ID so the dispatcher can look it up in the store.
type stubEvent struct {
	ID uuid.UUID `json:"id"`
}

func newStubEvent() stubEvent { return stubEvent{ID: uuid.New()} }

func (e stubEvent) EventID() uuid.UUID  { return e.ID }
func (stubEvent) EventType() event.Type { return event.TypeBlock }
func (stubEvent) NodeID() uuid.UUID     { return uuid.Nil }

const stubEventType = "dispatch.stubEvent"

// fakeEventCodec encodes and decodes stubEvent as JSON, or fails to encode
// with encodeErr when it is set.
type fakeEventCodec struct {
	encodeErr error
}

func (c *fakeEventCodec) Encode(e event.Event) (string, []byte, error) {
	if c.encodeErr != nil {
		return "", nil, c.encodeErr
	}
	payload, err := json.Marshal(e)
	return reflect.TypeOf(e).String(), payload, err
}

func (c *fakeEventCodec) Decode(eventType string, payload []byte) (event.Event, error) {
	if eventType != stubEventType {
		return nil, errors.New("unknown event type: " + eventType)
	}
	var e stubEvent
	if err := json.Unmarshal(payload, &e); err != nil {
		return nil, err
	}
	return e, nil
}

var _ EventCodec = (*fakeEventCodec)(nil)

// recordingLogger counts Info and Debug calls made with a context.
type recordingLogger struct {
	mu    sync.Mutex
	info  int
	debug int
}

func (l *recordingLogger) Debug(string, ...any)                         {}
func (l *recordingLogger) Info(string, ...any)                          {}
func (l *recordingLogger) Warn(string, ...any)                          {}
func (l *recordingLogger) Error(string, ...any)                         {}
func (l *recordingLogger) WarnWithCtx(context.Context, string, ...any)  {}
func (l *recordingLogger) ErrorWithCtx(context.Context, string, ...any) {}
func (l *recordingLogger) DebugWithCtx(context.Context, string, ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.debug++
}

func (l *recordingLogger) InfoWithCtx(context.Context, string, ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.info++
}

// fakeTrigger is a trigger whose behavior is configured per test. The
// dispatcher keys triggers by their type name, so tests that need several
// triggers use the distinct types declared below.
type fakeTrigger struct {
	supports  bool
	err       error
	processed atomic.Int32
	lastCtx   context.Context
}

func (f *fakeTrigger) Supports(event.Event) bool { return f.supports }

func (f *fakeTrigger) Process(ctx context.Context, _ event.Event) error {
	f.processed.Add(1)
	f.lastCtx = ctx
	return f.err
}

type otherFakeTrigger struct{ fakeTrigger }

type thirdFakeTrigger struct{ fakeTrigger }

const (
	fakeTriggerName      = "dispatch.fakeTrigger"
	otherFakeTriggerName = "dispatch.otherFakeTrigger"
	thirdFakeTriggerName = "dispatch.thirdFakeTrigger"
)

// fakeEventStoreStore is an in-memory appstore.EventStoreStore. Every Save
// and SaveEventConsumer is recorded (Save deep-copying the consumers, so later
// mutations do not leak into the history) together with the context it was
// called with.
type fakeEventStoreStore struct {
	mu                sync.Mutex
	records           map[uuid.UUID]eventstore.EventStore
	saves             []eventstore.EventStore
	saveCtxs          []context.Context
	consumerSaves     []eventstore.EventConsumer
	consumerSaveCtxs  []context.Context
	getErr            error
	saveErr           error
	consumerSaveErrAt map[int]error // 0-based index of the SaveEventConsumer call that fails
}

func newFakeEventStoreStore() *fakeEventStoreStore {
	return &fakeEventStoreStore{
		records:           map[uuid.UUID]eventstore.EventStore{},
		consumerSaveErrAt: map[int]error{},
	}
}

func (s *fakeEventStoreStore) Get(_ context.Context, id uuid.UUID) (eventstore.EventStore, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.getErr != nil {
		return eventstore.EventStore{}, s.getErr
	}
	r, ok := s.records[id]
	if !ok {
		return eventstore.EventStore{}, domainerrors.NewEntityNotFoundError("EventStore", id)
	}
	return cloneEventStore(r), nil
}

func (s *fakeEventStoreStore) Save(ctx context.Context, es eventstore.EventStore) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saves = append(s.saves, cloneEventStore(es))
	s.saveCtxs = append(s.saveCtxs, ctx)
	if s.saveErr != nil {
		return s.saveErr
	}
	s.records[es.ID] = cloneEventStore(es)
	return nil
}

// SaveEventConsumer upserts the consumer by its ID into the event named by
// its EventStore.ID, like the GORM store.
func (s *fakeEventStoreStore) SaveEventConsumer(ctx context.Context, consumer eventstore.EventConsumer) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := len(s.consumerSaves)
	s.consumerSaves = append(s.consumerSaves, consumer)
	s.consumerSaveCtxs = append(s.consumerSaveCtxs, ctx)
	if err := s.consumerSaveErrAt[idx]; err != nil {
		return err
	}
	es, ok := s.records[consumer.EventStore.ID]
	if !ok {
		return domainerrors.NewEntityNotFoundError("EventStore", consumer.EventStore.ID)
	}
	consumers := append([]eventstore.EventConsumer(nil), es.EventConsumers...)
	i := slices.IndexFunc(consumers, func(c eventstore.EventConsumer) bool { return c.ID == consumer.ID })
	if i < 0 {
		consumers = append(consumers, consumer)
	} else {
		consumers[i] = consumer
	}
	es.EventConsumers = consumers
	s.records[es.ID] = es
	return nil
}

func (s *fakeEventStoreStore) Supports(store.Type, reflect.Type) bool { return true }

// ClaimPendingEvents and UpdateStuckEventConsumers belong to the relay; the
// tests using this fake never call them.
func (s *fakeEventStoreStore) ClaimPendingEvents(context.Context, int) ([]eventstore.EventStore, error) {
	return nil, nil
}

func (s *fakeEventStoreStore) UpdateStuckEventConsumers(context.Context, time.Time) (int64, error) {
	return 0, nil
}

// record returns the event currently stored under id, failing the test if
// there is none.
func (s *fakeEventStoreStore) record(t *testing.T, id uuid.UUID) eventstore.EventStore {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	es, ok := s.records[id]
	require.True(t, ok, "expected event %s to be stored", id)
	return cloneEventStore(es)
}

func cloneEventStore(es eventstore.EventStore) eventstore.EventStore {
	es.EventConsumers = append([]eventstore.EventConsumer(nil), es.EventConsumers...)
	return es
}

// fakeTransaction counts Commit and Rollback calls; they return commitErr
// and rollbackErr respectively. A successful Commit runs the AfterCommit
// callbacks, as the real implementation does.
type fakeTransaction struct {
	commits     atomic.Int32
	rollbacks   atomic.Int32
	commitErr   error
	rollbackErr error
	afterCommit []func()
}

func (t *fakeTransaction) Commit() error {
	t.commits.Add(1)
	if t.commitErr != nil {
		return t.commitErr
	}
	for _, fn := range t.afterCommit {
		fn()
	}
	return nil
}
func (t *fakeTransaction) Rollback() error {
	t.rollbacks.Add(1)
	return t.rollbackErr
}
func (t *fakeTransaction) AfterCommit(fn func()) {
	t.afterCommit = append(t.afterCommit, fn)
}

type txCtxKey struct{}

// fakeTransactionManager stores a fresh fakeTransaction in the context on
// every WithNewTransactionValue and keeps track of all of them. When beginErr
// is set, beginning a transaction fails with it instead; every transaction it
// begins fails its Commit with commitErr and its Rollback with rollbackErr.
type fakeTransactionManager struct {
	mu          sync.Mutex
	txs         []*fakeTransaction
	beginErr    error
	commitErr   error
	rollbackErr error
}

func (m *fakeTransactionManager) WithTransactionValue(parent context.Context) (context.Context, error) {
	if m.HasTransactionValue(parent) {
		return parent, nil
	}
	return m.WithNewTransactionValue(parent)
}

func (m *fakeTransactionManager) WithNewTransactionValue(parent context.Context) (context.Context, error) {
	if m.beginErr != nil {
		return nil, m.beginErr
	}
	tx := &fakeTransaction{commitErr: m.commitErr, rollbackErr: m.rollbackErr}
	m.mu.Lock()
	m.txs = append(m.txs, tx)
	m.mu.Unlock()
	return context.WithValue(parent, txCtxKey{}, tx), nil
}

func (m *fakeTransactionManager) TransactionValue(ctx context.Context) db.Transaction {
	if tx, ok := ctx.Value(txCtxKey{}).(*fakeTransaction); ok {
		return tx
	}
	return nil
}

func (m *fakeTransactionManager) HasTransactionValue(ctx context.Context) bool {
	return ctx.Value(txCtxKey{}) != nil
}

func (m *fakeTransactionManager) transactions() []*fakeTransaction {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]*fakeTransaction(nil), m.txs...)
}

// --- helpers ---

func newTestDispatcher(async bool) (*EventDispatcher, *fakeEventStoreStore, *fakeTransactionManager) {
	s := newFakeEventStoreStore()
	tm := &fakeTransactionManager{}
	return NewEventDispatcher(s, &fakeEventCodec{}, tm, nil, async), s, tm
}

func consumersByType(es eventstore.EventStore) map[string]eventstore.Status {
	out := make(map[string]eventstore.Status, len(es.EventConsumers))
	for _, c := range es.EventConsumers {
		out[c.Type] = c.Status
	}
	return out
}

func storedEventStore(t *testing.T, id uuid.UUID, consumers ...eventstore.EventConsumer) eventstore.EventStore {
	t.Helper()
	es, err := eventstore.NewEventStore(id, stubEventType, []byte(`{}`), consumers, "", eventstore.Memory)
	require.NoError(t, err)
	return es
}

func consumer(t *testing.T, name string, status eventstore.Status) eventstore.EventConsumer {
	t.Helper()
	c, err := eventstore.NewEventConsumer(uuid.New(), name, string(status))
	require.NoError(t, err)
	return c
}

// --- AddTrigger ---

func TestEventDispatcher_AddTrigger_KeysByTypeName(t *testing.T) {
	d, _, _ := newTestDispatcher(false)

	d.AddTrigger(&fakeTrigger{})
	d.AddTrigger(&otherFakeTrigger{})

	require.Len(t, d.triggers, 2)
	assert.Contains(t, d.triggers, fakeTriggerName)
	assert.Contains(t, d.triggers, otherFakeTriggerName)
}

func TestEventDispatcher_AddTrigger_SameTypeReplacesPrevious(t *testing.T) {
	d, _, _ := newTestDispatcher(false)
	first := &fakeTrigger{}
	second := &fakeTrigger{}

	d.AddTrigger(first)
	d.AddTrigger(second)

	require.Len(t, d.triggers, 1)
	assert.Same(t, second, d.triggers[fakeTriggerName])
}

func TestEventDispatcher_AddTrigger_RetryableTriggerIsKeyedByWrappedType(t *testing.T) {
	d, _, _ := newTestDispatcher(false)

	d.AddTrigger(trigger.NewRetryablePermanentTrigger("fake", &fakeTrigger{}, nil, nil))

	assert.Contains(t, d.triggers, fakeTriggerName)
}

// --- EventTriggers ---

func TestEventDispatcher_EventTriggers_ReturnsOnlySupportingTriggersByName(t *testing.T) {
	d, _, _ := newTestDispatcher(false)
	first := &fakeTrigger{supports: true}
	other := &otherFakeTrigger{fakeTrigger{supports: true}}
	d.AddTrigger(first)
	d.AddTrigger(other)
	d.AddTrigger(&thirdFakeTrigger{fakeTrigger{supports: false}})

	got := d.EventTriggers(newStubEvent())

	require.Len(t, got, 2)
	assert.Same(t, first, got[fakeTriggerName])
	assert.Same(t, other, got[otherFakeTriggerName])
}

func TestEventDispatcher_EventTriggers_NoneSupportingReturnsEmptyMap(t *testing.T) {
	d, _, _ := newTestDispatcher(false)
	d.AddTrigger(&fakeTrigger{supports: false})

	got := d.EventTriggers(newStubEvent())

	assert.NotNil(t, got)
	assert.Empty(t, got)
}

// A retryable trigger is returned as registered, under its wrapped trigger's
// name, which is the consumer type the relay looks it up by.
func TestEventDispatcher_EventTriggers_RetryableTriggerIsKeyedByWrappedType(t *testing.T) {
	d, _, _ := newTestDispatcher(false)
	retryable := trigger.NewRetryablePermanentTrigger("fake", &fakeTrigger{supports: true}, nil, nil)
	d.AddTrigger(retryable)

	got := d.EventTriggers(newStubEvent())

	require.Len(t, got, 1)
	assert.Same(t, retryable, got[fakeTriggerName])
}

// The returned map is a copy: changing it does not change the registered triggers.
func TestEventDispatcher_EventTriggers_ReturnsACopy(t *testing.T) {
	d, _, _ := newTestDispatcher(false)
	d.AddTrigger(&fakeTrigger{supports: true})

	delete(d.EventTriggers(newStubEvent()), fakeTriggerName)

	assert.Len(t, d.EventTriggers(newStubEvent()), 1)
}

// --- DecodeEvent ---

// The relay decodes what Dispatch stored with the dispatcher's codec, so it
// processes the event that was dispatched.
func TestEventDispatcher_DecodeEvent_RebuildsTheEventDispatchStores(t *testing.T) {
	d, s, _ := newTestDispatcher(true)
	e := newStubEvent()
	require.NoError(t, d.Dispatch(context.Background(), e))
	stored := s.record(t, e.EventID())

	got, err := d.DecodeEvent(stored.Type, stored.Payload)

	require.NoError(t, err)
	assert.Equal(t, e, got)
}

func TestEventDispatcher_DecodeEvent_CodecErrorIsReturned(t *testing.T) {
	d, _, _ := newTestDispatcher(false)

	got, err := d.DecodeEvent("dispatch.unknownEvent", []byte(`{}`))

	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown event type: dispatch.unknownEvent")
	assert.Nil(t, got)
}

// --- Dispatch: storing the event (outbox) ---

func TestEventDispatcher_Dispatch_NilEventReturnsError(t *testing.T) {
	d, s, _ := newTestDispatcher(false)

	err := d.Dispatch(context.Background(), nil)

	require.Error(t, err)
	assert.Empty(t, s.saves)
}

func TestEventDispatcher_Dispatch_StoresEventWithPendingConsumersForSupportingTriggers(t *testing.T) {
	d, s, _ := newTestDispatcher(true)
	d.AddTrigger(&fakeTrigger{supports: true})
	d.AddTrigger(&otherFakeTrigger{fakeTrigger{supports: true}})
	d.AddTrigger(&thirdFakeTrigger{fakeTrigger{supports: false}})
	e := newStubEvent()

	require.NoError(t, d.Dispatch(context.Background(), e))

	require.Len(t, s.saves, 1)
	saved := s.saves[0]
	assert.Equal(t, e.ID, saved.ID)
	assert.Equal(t, stubEventType, saved.Type)
	assert.JSONEq(t, `{"id":"`+e.ID.String()+`"}`, string(saved.Payload))
	assert.Equal(t, eventstore.Memory, saved.PublicationType)
	assert.Equal(t, map[string]eventstore.Status{
		fakeTriggerName:      eventstore.Pending,
		otherFakeTriggerName: eventstore.Pending,
	}, consumersByType(saved))
}

func TestEventDispatcher_Dispatch_EncodeErrorIsReturnedAndNothingIsStored(t *testing.T) {
	encodeErr := errors.New("unsupported event")
	s := newFakeEventStoreStore()
	d := NewEventDispatcher(s, &fakeEventCodec{encodeErr: encodeErr}, &fakeTransactionManager{}, nil, false)
	trg := &fakeTrigger{supports: true}
	d.AddTrigger(trg)

	err := d.Dispatch(context.Background(), newStubEvent())

	require.ErrorIs(t, err, encodeErr)
	assert.Empty(t, s.saves)
	assert.Zero(t, trg.processed.Load(), "triggers must not run when the event could not be encoded")
}

func TestEventDispatcher_Dispatch_NoSupportingTriggersStoresEventWithoutConsumers(t *testing.T) {
	d, s, _ := newTestDispatcher(false)
	d.AddTrigger(&fakeTrigger{supports: false})

	require.NoError(t, d.Dispatch(context.Background(), newStubEvent()))

	require.Len(t, s.saves, 1)
	assert.Empty(t, s.saves[0].EventConsumers)
}

func TestEventDispatcher_Dispatch_GetErrorIsPropagated(t *testing.T) {
	d, s, _ := newTestDispatcher(false)
	trg := &fakeTrigger{supports: true}
	d.AddTrigger(trg)
	s.getErr = errors.New("db down")

	err := d.Dispatch(context.Background(), newStubEvent())

	require.ErrorIs(t, err, s.getErr)
	assert.Empty(t, s.saves)
	assert.Zero(t, trg.processed.Load())
}

func TestEventDispatcher_Dispatch_InitialSaveErrorIsPropagated(t *testing.T) {
	d, s, _ := newTestDispatcher(false)
	trg := &fakeTrigger{supports: true}
	d.AddTrigger(trg)
	s.saveErr = errors.New("insert failed")

	err := d.Dispatch(context.Background(), newStubEvent())

	require.ErrorIs(t, err, s.saveErr)
	assert.Zero(t, trg.processed.Load(), "triggers must not run when the event could not be stored")
}

// --- Dispatch: asynchronous processing ---

func TestEventDispatcher_Dispatch_AsyncDoesNotProcessTriggers(t *testing.T) {
	d, s, tm := newTestDispatcher(true)
	trg := &fakeTrigger{supports: true}
	d.AddTrigger(trg)

	require.NoError(t, d.Dispatch(context.Background(), newStubEvent()))

	assert.Zero(t, trg.processed.Load())
	assert.Empty(t, tm.transactions())
	require.Len(t, s.saves, 1)
	assert.Equal(t, eventstore.Pending, consumersByType(s.saves[0])[fakeTriggerName])
}

// --- Dispatch: synchronous processing ---

func TestEventDispatcher_Dispatch_SyncProcessesSupportingTriggersAndMarksThemSucceeded(t *testing.T) {
	d, s, _ := newTestDispatcher(false)
	supporting := &fakeTrigger{supports: true}
	other := &otherFakeTrigger{fakeTrigger{supports: true}}
	nonSupporting := &thirdFakeTrigger{fakeTrigger{supports: false}}
	d.AddTrigger(supporting)
	d.AddTrigger(other)
	d.AddTrigger(nonSupporting)
	e := newStubEvent()

	require.NoError(t, d.Dispatch(context.Background(), e))

	assert.Equal(t, int32(1), supporting.processed.Load())
	assert.Equal(t, int32(1), other.processed.Load())
	assert.Zero(t, nonSupporting.processed.Load())
	// Each status update saves only its own consumer, named after its event.
	require.Len(t, s.saves, 1, "the event is stored once; status updates do not re-save it")
	require.Len(t, s.consumerSaves, 2)
	for _, c := range s.consumerSaves {
		assert.Equal(t, e.ID, c.EventStore.ID)
		assert.Equal(t, eventstore.Succeeded, c.Status)
	}
	assert.Equal(t, map[string]eventstore.Status{
		fakeTriggerName:      eventstore.Succeeded,
		otherFakeTriggerName: eventstore.Succeeded,
	}, consumersByType(s.record(t, e.ID)))
}

// Each consumer runs in its own transaction, shared by the trigger and the
// consumer status update, which is committed once both succeed.
func TestEventDispatcher_Dispatch_SyncRunsEachConsumerInItsOwnCommittedTransaction(t *testing.T) {
	d, s, tm := newTestDispatcher(false)
	trg := &fakeTrigger{supports: true}
	d.AddTrigger(trg)

	require.NoError(t, d.Dispatch(context.Background(), newStubEvent()))

	txs := tm.transactions()
	require.Len(t, txs, 1)
	assert.Same(t, txs[0], tm.TransactionValue(trg.lastCtx), "trigger must run inside the consumer transaction")
	require.Len(t, s.saveCtxs, 1)
	assert.False(t, tm.HasTransactionValue(s.saveCtxs[0]), "the outbox insert must not run in the consumer transaction")
	require.Len(t, s.consumerSaveCtxs, 1)
	assert.Same(t, txs[0], tm.TransactionValue(s.consumerSaveCtxs[0]), "status update must share the trigger transaction")
	assert.Equal(t, int32(1), txs[0].commits.Load())
	assert.Zero(t, txs[0].rollbacks.Load())
}

func TestEventDispatcher_Dispatch_SyncProcessErrorRollsBackAndKeepsConsumerPending(t *testing.T) {
	d, s, tm := newTestDispatcher(false)
	processErr := errors.New("broadcast failed")
	d.AddTrigger(&fakeTrigger{supports: true, err: processErr})
	e := newStubEvent()

	err := d.Dispatch(context.Background(), e)

	require.ErrorIs(t, err, processErr)
	assert.Contains(t, err.Error(), "process error for consumer "+fakeTriggerName+" of event "+stubEventType)
	assert.Empty(t, s.consumerSaves, "consumer status must not be updated when the trigger fails")
	assert.Equal(t, eventstore.Pending, consumersByType(s.record(t, e.ID))[fakeTriggerName])
	txs := tm.transactions()
	require.Len(t, txs, 1)
	assert.Equal(t, int32(1), txs[0].rollbacks.Load())
	assert.Zero(t, txs[0].commits.Load())
}

// When the consumer transaction cannot be begun, the trigger must not run at
// all: it would otherwise do its work outside the transaction meant to make it
// atomic with the consumer status update.
func TestEventDispatcher_Dispatch_SyncBeginErrorSkipsTrigger(t *testing.T) {
	d, s, tm := newTestDispatcher(false)
	trg := &fakeTrigger{supports: true}
	d.AddTrigger(trg)
	tm.beginErr = errors.New("too many connections")
	e := newStubEvent()

	err := d.Dispatch(context.Background(), e)

	require.ErrorIs(t, err, tm.beginErr)
	assert.Contains(t, err.Error(), "transaction begin error for consumer "+fakeTriggerName+" of event "+stubEventType)
	assert.Zero(t, trg.processed.Load())
	assert.Empty(t, s.consumerSaves, "only the outbox insert; the consumer status is not updated")
	assert.Equal(t, eventstore.Pending, consumersByType(s.record(t, e.ID))[fakeTriggerName])
}

func TestEventDispatcher_Dispatch_SyncStatusSaveErrorRollsBack(t *testing.T) {
	d, s, tm := newTestDispatcher(false)
	d.AddTrigger(&fakeTrigger{supports: true})
	saveErr := errors.New("update failed")
	s.consumerSaveErrAt[0] = saveErr

	err := d.Dispatch(context.Background(), newStubEvent())

	require.ErrorIs(t, err, saveErr)
	assert.Contains(t, err.Error(), "save error for consumer "+fakeTriggerName+" of event "+stubEventType)
	txs := tm.transactions()
	require.Len(t, txs, 1)
	assert.Equal(t, int32(1), txs[0].rollbacks.Load())
	assert.Zero(t, txs[0].commits.Load())
}

func TestEventDispatcher_Dispatch_SyncCommitErrorIsReported(t *testing.T) {
	d, _, tm := newTestDispatcher(false)
	trg := &fakeTrigger{supports: true}
	d.AddTrigger(trg)
	tm.commitErr = errors.New("serialization failure")

	err := d.Dispatch(context.Background(), newStubEvent())

	require.ErrorIs(t, err, tm.commitErr)
	assert.Contains(t, err.Error(), "transaction commit error for consumer "+fakeTriggerName+" of event "+stubEventType)
	assert.Equal(t, int32(1), trg.processed.Load())
	txs := tm.transactions()
	require.Len(t, txs, 1)
	assert.Equal(t, int32(1), txs[0].commits.Load())
}

// A failed rollback is reported together with the error that caused it, and
// names the consumer and event it happened on.
func TestEventDispatcher_Dispatch_SyncRollbackErrorIsReported(t *testing.T) {
	t.Run("AfterProcessError", func(t *testing.T) {
		d, _, tm := newTestDispatcher(false)
		processErr := errors.New("broadcast failed")
		tm.rollbackErr = errors.New("connection lost")
		d.AddTrigger(&fakeTrigger{supports: true, err: processErr})

		err := d.Dispatch(context.Background(), newStubEvent())

		require.ErrorIs(t, err, processErr)
		require.ErrorIs(t, err, tm.rollbackErr)
		assert.Contains(t, err.Error(), "transaction rollback error for consumer "+fakeTriggerName+" of event "+stubEventType)
		assert.Contains(t, err.Error(), "process error")
	})

	t.Run("AfterSaveError", func(t *testing.T) {
		d, s, tm := newTestDispatcher(false)
		saveErr := errors.New("update failed")
		s.consumerSaveErrAt[0] = saveErr
		tm.rollbackErr = errors.New("connection lost")
		d.AddTrigger(&fakeTrigger{supports: true})

		err := d.Dispatch(context.Background(), newStubEvent())

		require.ErrorIs(t, err, saveErr)
		require.ErrorIs(t, err, tm.rollbackErr)
		assert.Contains(t, err.Error(), "transaction rollback error for consumer "+fakeTriggerName+" of event "+stubEventType)
		assert.Contains(t, err.Error(), "save error")
	})
}

func TestEventDispatcher_Dispatch_SyncConsumerWithoutTriggerReturnsError(t *testing.T) {
	d, s, _ := newTestDispatcher(false)
	e := newStubEvent()
	s.records[e.ID] = storedEventStore(t, e.ID, consumer(t, "dispatch.unregisteredTrigger", eventstore.Pending))

	err := d.Dispatch(context.Background(), e)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "dispatch.unregisteredTrigger")
}

// A redelivered event is not stored again: its consumers are read back from
// the store, so a trigger registered after the event was first stored does
// not become a consumer.
func TestEventDispatcher_Dispatch_ExistingEventUsesStoredConsumers(t *testing.T) {
	d, s, _ := newTestDispatcher(false)
	stored := &fakeTrigger{supports: true}
	notStored := &otherFakeTrigger{fakeTrigger{supports: true}}
	d.AddTrigger(stored)
	d.AddTrigger(notStored)
	e := newStubEvent()
	s.records[e.ID] = storedEventStore(t, e.ID, consumer(t, fakeTriggerName, eventstore.Pending))

	require.NoError(t, d.Dispatch(context.Background(), e))

	assert.Equal(t, int32(1), stored.processed.Load())
	assert.Zero(t, notStored.processed.Load())
	assert.Empty(t, s.saves, "no new outbox record is stored")
	require.Len(t, s.consumerSaves, 1, "only the status update is saved")
	assert.Equal(t, map[string]eventstore.Status{
		fakeTriggerName: eventstore.Succeeded,
	}, consumersByType(s.record(t, e.ID)))
}

// On redelivery, consumers already marked as succeeded are skipped, even when
// their trigger is no longer registered.
func TestEventDispatcher_Dispatch_ExistingEventSkipsSucceededConsumers(t *testing.T) {
	d, s, tm := newTestDispatcher(false)
	succeeded := &fakeTrigger{supports: true}
	pending := &otherFakeTrigger{fakeTrigger{supports: true}}
	d.AddTrigger(succeeded)
	d.AddTrigger(pending)
	e := newStubEvent()
	s.records[e.ID] = storedEventStore(t, e.ID,
		consumer(t, fakeTriggerName, eventstore.Succeeded),
		consumer(t, otherFakeTriggerName, eventstore.Pending),
		consumer(t, "dispatch.unregisteredTrigger", eventstore.Succeeded),
	)

	require.NoError(t, d.Dispatch(context.Background(), e))

	assert.Zero(t, succeeded.processed.Load())
	assert.Equal(t, int32(1), pending.processed.Load())
	assert.Len(t, tm.transactions(), 1, "only the pending consumer opens a transaction")
	require.Len(t, s.consumerSaves, 1, "only the pending consumer's status is saved")
	assert.Equal(t, otherFakeTriggerName, s.consumerSaves[0].Type)
	assert.Equal(t, map[string]eventstore.Status{
		fakeTriggerName:                eventstore.Succeeded,
		otherFakeTriggerName:           eventstore.Succeeded,
		"dispatch.unregisteredTrigger": eventstore.Succeeded,
	}, consumersByType(s.record(t, e.ID)))
}

// --- logging ---

func TestEventDispatcher_Dispatch_LogsAtInfo(t *testing.T) {
	logger := &recordingLogger{}
	logging.SetDefaultLogger(logger)
	d, _, _ := newTestDispatcher(false)

	require.NoError(t, d.Dispatch(context.Background(), newStubEvent()))

	assert.Equal(t, 1, logger.info)
	assert.Zero(t, logger.debug)
}

func TestEventDispatcher_Dispatch_ExcludedEventLogsAtDebug(t *testing.T) {
	logger := &recordingLogger{}
	logging.SetDefaultLogger(logger)
	d := NewEventDispatcher(newFakeEventStoreStore(), &fakeEventCodec{}, &fakeTransactionManager{}, []string{stubEventType}, false)

	require.NoError(t, d.Dispatch(context.Background(), newStubEvent()))

	assert.Zero(t, logger.info)
	assert.Equal(t, 1, logger.debug)
}

// --- concurrency ---

// Registering triggers while dispatching must not race; meaningful under
// `go test -race`.
func TestEventDispatcher_ConcurrentAddTriggerAndDispatch(t *testing.T) {
	d, _, _ := newTestDispatcher(true)

	var wg sync.WaitGroup
	for range 20 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			d.AddTrigger(&fakeTrigger{supports: true})
		}()
		go func() {
			defer wg.Done()
			assert.NoError(t, d.Dispatch(context.Background(), newStubEvent()))
		}()
	}
	wg.Wait()
}
