//go:build test

package node

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/store"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/broadcast"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/configurationmanager"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/db"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/interactor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/logging"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/retry"
	appstore "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/store"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/subscription"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/trigger"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/block"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/broadcaster"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/broadcaster/target"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/decoder"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/eventstore"
	domainfilter "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter/solana"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/httpclient"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/node"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/infrastructure/dispatch"
)

// --- stubs ---

// fakeCollectionConfigManager is a hand-written test double satisfying every
// configurationmanager.CollectionConfigurationManager[T]-shaped port
// (NodeConfigurationManager, BroadcasterConfigurationManager,
// BroadcasterConfigurationConfigurationManager, FilterConfigurationManager)
// structurally, without one bespoke fake per port.
type fakeCollectionConfigManager[T any] struct {
	mu     sync.Mutex
	calls  int
	result []T
	err    error
}

func (m *fakeCollectionConfigManager[T]) Load(context.Context) ([]T, error) {
	m.mu.Lock()
	m.calls++
	m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	return m.result, nil
}

func (m *fakeCollectionConfigManager[T]) callCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls
}

// RegisterMapper satisfies configurationmanager.BroadcasterConfigurationConfigurationManager
// when fakeCollectionConfigManager is instantiated as fakeCollectionConfigManager[broadcaster.Configuration].
// node_initializer never calls it, so there's nothing for the fake to record.
func (m *fakeCollectionConfigManager[T]) RegisterMapper(context.Context, string, func(ctx context.Context, source broadcaster.Configuration) (broadcaster.Configuration, error)) error {
	return nil
}

// fakeConfigManager is the single-value counterpart, satisfying
// configurationmanager.ConfigurationManager[T]-shaped ports
// (HttpClientConfigurationManager).
type fakeConfigManager[T any] struct {
	mu     sync.Mutex
	calls  int
	result T
	err    error
}

func (m *fakeConfigManager[T]) Load(context.Context) (T, error) {
	m.mu.Lock()
	m.calls++
	m.mu.Unlock()
	if m.err != nil {
		var zero T
		return zero, m.err
	}
	return m.result, nil
}

func (m *fakeConfigManager[T]) callCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls
}

// recordingLogger is a hand-written test double for logging.Logger that
// counts Error/ErrorWithCtx calls, letting tests assert every failing node
// in a batch was logged rather than the loop bailing out after the first.
type recordingLogger struct {
	mu     sync.Mutex
	errors int
}

func (l *recordingLogger) Debug(string, ...any) {}
func (l *recordingLogger) Info(string, ...any)  {}
func (l *recordingLogger) Warn(string, ...any)  {}
func (l *recordingLogger) Error(string, ...any) {
	l.mu.Lock()
	l.errors++
	l.mu.Unlock()
}
func (l *recordingLogger) DebugWithCtx(context.Context, string, ...any) {}
func (l *recordingLogger) InfoWithCtx(context.Context, string, ...any)  {}
func (l *recordingLogger) WarnWithCtx(context.Context, string, ...any)  {}
func (l *recordingLogger) ErrorWithCtx(context.Context, string, ...any) {
	l.mu.Lock()
	l.errors++
	l.mu.Unlock()
}

func (l *recordingLogger) errorCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.errors
}

// useRecordingLogger swaps the package-level default logger for a
// recordingLogger for the duration of the test.
func useRecordingLogger(t *testing.T) *recordingLogger {
	t.Helper()
	logger := &recordingLogger{}
	logging.SetDefaultLogger(logger)
	t.Cleanup(func() { logging.SetDefaultLogger(logging.NewSlogLogger(slog.Default())) })
	return logger
}

// fakeProducer is a hand-written test double for broadcast.Producer that
// records how many times Produce was called and every event it was given.
type fakeProducer struct {
	mu       sync.Mutex
	supports broadcaster.Type
	produced int
	events   []event.Event
}

func (p *fakeProducer) Supports(t broadcaster.Type) bool { return t == p.supports }

func (p *fakeProducer) Produce(_ context.Context, _ broadcaster.Broadcaster, _ broadcaster.Configuration, e event.Event) error {
	p.mu.Lock()
	p.produced++
	p.events = append(p.events, e)
	p.mu.Unlock()
	return nil
}

func (p *fakeProducer) producedCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.produced
}

func (p *fakeProducer) producedEvents() []event.Event {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]event.Event(nil), p.events...)
}

// fakeDecoder is a hand-written test double for decoder.Decoder that treats
// every instruction as a match, decoding it to an empty parameter list.
type fakeDecoder struct{}

func (fakeDecoder) Decode(domainfilter.Specification, decoder.RawPayload) ([]parameter.ContractEventParameter, error) {
	return []parameter.ContractEventParameter{}, nil
}

// fakeBlockEventStore, fakeTransactionEventStore and fakeContractEventStore
// are hand-written, do-nothing test doubles for the store.BlockEventStore /
// TransactionEventStore / ContractEventStore ports, letting a eventStores map be
// populated without a real persistence adapter.
type fakeBlockEventStore[D event.BlockEvent] struct{}

func (fakeBlockEventStore[D]) Save(context.Context, D) error          { return nil }
func (fakeBlockEventStore[D]) Supports(store.Type, reflect.Type) bool { return true }
func (fakeBlockEventStore[D]) GetLatest(context.Context, uuid.UUID) (uint64, error) {
	return 0, nil
}

type fakeLatestBlockStore struct{}

func (fakeLatestBlockStore) Save(context.Context, event.Event) error { return nil }
func (fakeLatestBlockStore) Supports(store.Type, reflect.Type) bool  { return true }
func (fakeLatestBlockStore) Get(context.Context, uuid.UUID) (uint64, time.Time, error) {
	return 0, time.Now(), nil
}
func (fakeLatestBlockStore) Advance(context.Context, uuid.UUID, uint64) error { return nil }

var _ appstore.BlockEventStore[event.SolanaBlockEvent] = fakeBlockEventStore[event.SolanaBlockEvent]{}

type fakeTransactionEventStore[D event.TransactionEvent] struct{}

func (fakeTransactionEventStore[D]) Save(context.Context, D) error          { return nil }
func (fakeTransactionEventStore[D]) Supports(store.Type, reflect.Type) bool { return true }

var _ appstore.TransactionEventStore[event.SolanaTransactionEvent] = fakeTransactionEventStore[event.SolanaTransactionEvent]{}

type fakeContractEventStore[D event.ContractEvent] struct{}

func (fakeContractEventStore[D]) Save(context.Context, D) error          { return nil }
func (fakeContractEventStore[D]) Supports(store.Type, reflect.Type) bool { return true }

var _ appstore.ContractEventStore[event.SolanaContractEvent] = fakeContractEventStore[event.SolanaContractEvent]{}

type fakeFilterStore struct{}

func (fakeFilterStore) Save(context.Context, domainfilter.Filter) error      { return nil }
func (fakeFilterStore) SaveAll(context.Context, []domainfilter.Filter) error { return nil }
func (fakeFilterStore) Supports(store.Type, reflect.Type) bool               { return true }

var _ appstore.FilterStore = fakeFilterStore{}

// fakeEventStoreStore is an in-memory outbox for the dispatcher: it keeps the
// last saved record per event and reports unknown events as not found, the
// way the GORM store does.
type fakeEventStoreStore struct {
	mu          sync.Mutex
	records     map[uuid.UUID]eventstore.EventStore
	claims      int
	stuckClears int
}

func newFakeEventStoreStore() *fakeEventStoreStore {
	return &fakeEventStoreStore{records: map[uuid.UUID]eventstore.EventStore{}}
}

func (s *fakeEventStoreStore) Save(_ context.Context, es eventstore.EventStore) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	es.EventConsumers = append([]eventstore.EventConsumer(nil), es.EventConsumers...)
	s.records[es.ID] = es
	return nil
}

func (s *fakeEventStoreStore) Get(_ context.Context, id uuid.UUID) (eventstore.EventStore, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	es, ok := s.records[id]
	if !ok {
		return eventstore.EventStore{}, domainerrors.NewEntityNotFoundError("EventStore", id)
	}
	es.EventConsumers = append([]eventstore.EventConsumer(nil), es.EventConsumers...)
	return es, nil
}

// SaveEventConsumer upserts the consumer by its ID into the event named by
// its EventStore.ID, like the GORM store.
func (s *fakeEventStoreStore) SaveEventConsumer(_ context.Context, consumer eventstore.EventConsumer) error {
	s.mu.Lock()
	defer s.mu.Unlock()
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

// ClaimPendingEvents and UpdateStuckEventConsumers only count their calls, so
// the runner tests can tell whether the event store and janitor workers poll.
func (s *fakeEventStoreStore) ClaimPendingEvents(context.Context, int) ([]eventstore.EventStore, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.claims++
	return nil, nil
}

func (s *fakeEventStoreStore) UpdateStuckEventConsumers(context.Context, time.Time) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stuckClears++
	return 0, nil
}

func (s *fakeEventStoreStore) claimCalls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.claims
}

func (s *fakeEventStoreStore) stuckClearCalls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stuckClears
}

func (s *fakeEventStoreStore) record(id uuid.UUID) (eventstore.EventStore, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	es, ok := s.records[id]
	return es, ok
}

var _ appstore.EventStoreStore = (*fakeEventStoreStore)(nil)

// fakeTransaction is a no-op db.Transaction.
type fakeTransaction struct{}

func (fakeTransaction) Commit() error      { return nil }
func (fakeTransaction) Rollback() error    { return nil }
func (fakeTransaction) AfterCommit(func()) {}

type txCtxKey struct{}

// fakeTransactionManager begins no-op transactions, so the dispatcher's
// synchronous path can run without a database.
type fakeTransactionManager struct{}

func (m fakeTransactionManager) WithTransactionValue(parent context.Context) (context.Context, error) {
	if m.HasTransactionValue(parent) {
		return parent, nil
	}
	return m.WithNewTransactionValue(parent)
}

func (fakeTransactionManager) WithNewTransactionValue(parent context.Context) (context.Context, error) {
	return context.WithValue(parent, txCtxKey{}, fakeTransaction{}), nil
}

func (fakeTransactionManager) TransactionValue(ctx context.Context) db.Transaction {
	if tx, ok := ctx.Value(txCtxKey{}).(fakeTransaction); ok {
		return tx
	}
	return nil
}

func (m fakeTransactionManager) HasTransactionValue(ctx context.Context) bool {
	return m.TransactionValue(ctx) != nil
}

var _ db.TransactionManager = fakeTransactionManager{}

// newSolanaEventStores builds the eventStores map initializeSolanaNode's POLL
// branch expects, keyed exactly the way persistencegormsetup.Setup keys the
// real one (concrete Solana event types only — never the BlockEvent
// interface) so a getStore lookup using the wrong type parameter fails the
// same way it would in production instead of being masked by an extra key.
func newSolanaEventStores() map[reflect.Type]any {
	return map[reflect.Type]any{
		reflect.TypeFor[event.SolanaBlockEvent]():       fakeBlockEventStore[event.SolanaBlockEvent]{},
		reflect.TypeFor[event.SolanaTransactionEvent](): fakeTransactionEventStore[event.SolanaTransactionEvent]{},
		reflect.TypeFor[event.SolanaContractEvent]():    fakeContractEventStore[event.SolanaContractEvent]{},
	}
}

// newFilterStores builds the filterStores map initializeSolanaNode's POLL
// branch expects, keyed the way persistencegormsetup.Setup keys the real one.
func newFilterStores() map[reflect.Type]any {
	return map[reflect.Type]any{
		reflect.TypeFor[domainfilter.Filter](): fakeFilterStore{},
	}
}

func newSolanaLatestBlockStore() appstore.LatestBlockStore {
	return fakeLatestBlockStore{}
}

// fastTriggerRetryConfigManager gives every trigger a single attempt, so a
// failing trigger never makes a test wait between retries.
func fastTriggerRetryConfigManager() *fakeConfigManager[*retry.TriggerPolicies] {
	rc := &common.RetryConfiguration{MaxRetries: 1, InitialDelay: time.Second, MaxDelay: time.Second, Multiplier: 1}
	return &fakeConfigManager[*retry.TriggerPolicies]{result: &retry.TriggerPolicies{Default: &retry.TriggerPolicy{RetryConfiguration: *rc}}}
}

// newTestNodeInitializer wires a DefaultNodeInitializer for tests that only
// exercise Initialize's own orchestration (config loading, per-node
// dispatch to initializeNode). The unused ports (producers, decoder,
// retryer, eventStores) are never reached by those paths, since every case here
// fails before addSolanaNodeSpecificTriggers/getStore would touch them.
func newTestNodeInitializer(
	nodeConfigManager configurationmanager.NodeConfigurationManager,
	httpClientConfigManager configurationmanager.HttpClientConfigurationManager,
) *DefaultNodeInitializer {
	return NewDefaultNodeInitializer(
		nodeConfigManager,
		&fakeCollectionConfigManager[*broadcaster.Broadcaster]{},
		&fakeCollectionConfigManager[broadcaster.Configuration]{},
		&fakeCollectionConfigManager[domainfilter.Filter]{},
		httpClientConfigManager,
		fastTriggerRetryConfigManager(),
		&fakeCollectionConfigManager[store.Configuration]{},
		nil,
		nil,
		nil,
		nil,
		retry.NewCustomRetryer(),
		nil,
		fakeTransactionManager{},
		nil,
		newFakeEventStoreStore(),
		eventcodec.NewJSONCodec(),
		map[reflect.Type]any{},
		nil,
		nil,
		nil,
	)
}

// newPubSubSolanaNode builds a minimal Solana node configured for the PUBSUB
// subscription method, which initializeSolanaNode does not (yet) support.
// Connection is deliberately left unset: the PubSub branch fails before
// n.Connection is ever read.
func newPubSubSolanaNode(t *testing.T) *node.Node {
	t.Helper()
	subscriptionConfig, err := node.NewSubscriptionConfiguration(node.NewPubSubBlockSubscriptionMethodConfiguration(), 0, false)
	require.NoError(t, err)
	return &node.Node{ID: uuid.New(), Type: node.TypeSolana, Subscription: subscriptionConfig}
}

// newPollSolanaNode builds a fully valid Solana node configured for the
// POLL subscription method over an HTTP connection, i.e. the one shape
// initializeSolanaNode actually knows how to wire up end to end.
func newPollSolanaNode(t *testing.T) *node.Node {
	t.Helper()
	return newPollSolanaNodeAt(t, "https://api.mainnet-beta.solana.com", "")
}

// newPollSolanaNodeAt is newPollSolanaNode with the node's endpoint URL and
// commitment chosen by the caller.
func newPollSolanaNodeAt(t *testing.T, url string, commitment common.Commitment) *node.Node {
	t.Helper()
	name, err := node.NewName("solana-mainnet")
	require.NoError(t, err)
	endpoint, err := common.NewConnectionEndpointFromURL(url)
	require.NoError(t, err)
	connection, err := common.NewHttpConnection(endpoint, common.DefaultRetryConfiguration(), nil)
	require.NoError(t, err)
	method, err := node.NewPollBlockSubscriptionMethodConfiguration(time.Second, 0)
	require.NoError(t, err)
	subscriptionConfig, err := node.NewSubscriptionConfiguration(method, 0, false)
	require.NoError(t, err)
	n, err := node.NewSolanaNode(uuid.New(), name, connection, subscriptionConfig, commitment, nil, nil, nil)
	require.NoError(t, err)
	return n
}

// fakeTransactionInteractor is a hand-written test double for
// interactor.TransactionInteractor. Subscribe records the addresses it
// was called with and returns txChan, which the test feeds. closed is closed
// by Close, which the subscriber calls when its goroutine exits.
type fakeTransactionInteractor struct {
	mu        sync.Mutex
	addresses [][]string
	txChan    chan block.SolanaSubscriptionUpdate
	errChan   chan error
	closed    chan struct{}
	closeOnce sync.Once
}

func newFakeTransactionInteractor() *fakeTransactionInteractor {
	return &fakeTransactionInteractor{
		txChan:  make(chan block.SolanaSubscriptionUpdate, 1),
		errChan: make(chan error, 1),
		closed:  make(chan struct{}),
	}
}

func (f *fakeTransactionInteractor) Type() interactor.Type { return interactor.TypeTransaction }

func (f *fakeTransactionInteractor) Subscribe(_ context.Context, addresses []string, _ *uint64) (<-chan block.SolanaSubscriptionUpdate, <-chan error, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.addresses = append(f.addresses, addresses)
	return f.txChan, f.errChan, nil
}

func (f *fakeTransactionInteractor) UpdateTransactionsAddresses(context.Context, []string) error {
	return nil
}

func (f *fakeTransactionInteractor) GetFirstAvailableSlot(context.Context) (*uint64, error) {
	return nil, nil
}

func (f *fakeTransactionInteractor) Stop() error { return nil }

func (f *fakeTransactionInteractor) Close() { f.closeOnce.Do(func() { close(f.closed) }) }

func (f *fakeTransactionInteractor) subscribedAddresses() [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]string(nil), f.addresses...)
}

var _ interactor.TransactionInteractor = (*fakeTransactionInteractor)(nil)

// fakeTransactionInteractorFactory is a hand-written test double for
// interactor.Factory[interactor.TransactionInteractor] that records every
// node it was asked to build an interactor for.
type fakeTransactionInteractorFactory struct {
	interactor interactor.TransactionInteractor
	err        error
	nodes      []*node.Node
}

func (f *fakeTransactionInteractorFactory) New(n *node.Node) (interactor.TransactionInteractor, error) {
	f.nodes = append(f.nodes, n)
	if f.err != nil {
		return nil, f.err
	}
	return f.interactor, nil
}

var _ interactor.Factory[interactor.TransactionInteractor] = (*fakeTransactionInteractorFactory)(nil)

// newGrpcSolanaNode builds a fully valid Solana node configured for the GRPC
// subscription method over an HTTP connection, with the backfill RPC a
// CONFIRMED GRPC node requires.
func newGrpcSolanaNode(t *testing.T) *node.Node {
	t.Helper()
	return newGrpcSolanaNodeWithBackfillRpc(t, "https://backfill.example.com")
}

// newGrpcSolanaNodeWithBackfillRpc builds a GRPC node like newGrpcSolanaNode,
// with a backfill RPC at backfillURL.
func newGrpcSolanaNodeWithBackfillRpc(t *testing.T, backfillURL string) *node.Node {
	t.Helper()
	name, err := node.NewName("solana-grpc")
	require.NoError(t, err)
	endpoint, err := common.NewConnectionEndpointFromURL("https://laserstream.example.com")
	require.NoError(t, err)
	connection, err := common.NewHttpConnection(endpoint, common.DefaultRetryConfiguration(), nil)
	require.NoError(t, err)
	method, err := node.NewGrpcTransactionSubscriptionMethodConfiguration("token", 10, 0, 0)
	require.NoError(t, err)
	subscriptionConfig, err := node.NewSubscriptionConfiguration(method, 0, false)
	require.NoError(t, err)
	backfillEndpoint, err := common.NewConnectionEndpointFromURL(backfillURL)
	require.NoError(t, err)
	backfillConnection, err := common.NewHttpConnection(backfillEndpoint, common.DefaultRetryConfiguration(), nil)
	require.NoError(t, err)
	poll, err := node.NewPollBlockSubscriptionMethodConfiguration(time.Second, 0)
	require.NoError(t, err)
	backfillSubscription, err := node.NewSubscriptionConfiguration(poll, 0, false)
	require.NoError(t, err)
	backfillRpc, err := node.NewBackfillRpc(backfillConnection, backfillSubscription)
	require.NoError(t, err)
	n, err := node.NewSolanaNode(uuid.New(), name, connection, subscriptionConfig, "", &backfillRpc, nil, nil)
	require.NoError(t, err)
	return n
}

// --- tests ---

func TestDefaultNodeInitializer_Initialize_NoNodes_ReturnsEmptyRunners(t *testing.T) {
	nodeConfigManager := &fakeCollectionConfigManager[*node.Node]{}
	httpClientConfigManager := &fakeConfigManager[*httpclient.HttpClient]{result: &httpclient.HttpClient{}}
	i := newTestNodeInitializer(nodeConfigManager, httpClientConfigManager)

	runners, err := i.Initialize(context.Background())

	require.NoError(t, err)
	assert.Empty(t, runners)
	assert.Equal(t, 1, nodeConfigManager.callCount())
	assert.Equal(t, 1, httpClientConfigManager.callCount())
}

func TestDefaultNodeInitializer_Initialize_NodeConfigLoadError_PropagatesAndSkipsHttpClientLoad(t *testing.T) {
	loadErr := errors.New("boom")
	nodeConfigManager := &fakeCollectionConfigManager[*node.Node]{err: loadErr}
	httpClientConfigManager := &fakeConfigManager[*httpclient.HttpClient]{result: &httpclient.HttpClient{}}
	i := newTestNodeInitializer(nodeConfigManager, httpClientConfigManager)

	runners, err := i.Initialize(context.Background())

	assert.ErrorIs(t, err, loadErr)
	assert.Nil(t, runners)
	assert.Equal(t, 1, nodeConfigManager.callCount())
	assert.Equal(t, 0, httpClientConfigManager.callCount())
}

func TestDefaultNodeInitializer_Initialize_HttpClientLoadError_Propagates(t *testing.T) {
	loadErr := errors.New("boom")
	nodeConfigManager := &fakeCollectionConfigManager[*node.Node]{}
	httpClientConfigManager := &fakeConfigManager[*httpclient.HttpClient]{err: loadErr}
	i := newTestNodeInitializer(nodeConfigManager, httpClientConfigManager)

	runners, err := i.Initialize(context.Background())

	assert.ErrorIs(t, err, loadErr)
	assert.Nil(t, runners)
	assert.Equal(t, 1, nodeConfigManager.callCount())
	assert.Equal(t, 1, httpClientConfigManager.callCount())
}

func TestDefaultNodeInitializer_Initialize_UnsupportedNodeType_LogsAndSkipsNode(t *testing.T) {
	logger := useRecordingLogger(t)

	n := &node.Node{ID: uuid.New(), Type: node.Type("EVM")}
	nodeConfigManager := &fakeCollectionConfigManager[*node.Node]{result: []*node.Node{n}}
	httpClientConfigManager := &fakeConfigManager[*httpclient.HttpClient]{result: &httpclient.HttpClient{}}
	i := newTestNodeInitializer(nodeConfigManager, httpClientConfigManager)

	runners, err := i.Initialize(context.Background())

	require.NoError(t, err)
	assert.Empty(t, runners)
	assert.Equal(t, 1, logger.errorCount())
	assert.Equal(t, 1, httpClientConfigManager.callCount())
}

func TestDefaultNodeInitializer_Initialize_UnsupportedSubscriptionMethod_LogsAndSkipsNode(t *testing.T) {
	logger := useRecordingLogger(t)

	n := newPubSubSolanaNode(t)
	nodeConfigManager := &fakeCollectionConfigManager[*node.Node]{result: []*node.Node{n}}
	httpClientConfigManager := &fakeConfigManager[*httpclient.HttpClient]{result: &httpclient.HttpClient{}}
	i := newTestNodeInitializer(nodeConfigManager, httpClientConfigManager)

	runners, err := i.Initialize(context.Background())

	require.NoError(t, err)
	assert.Empty(t, runners)
	assert.Equal(t, 1, logger.errorCount())
	assert.Equal(t, 1, httpClientConfigManager.callCount())
}

func TestDefaultNodeInitializer_Initialize_MultipleFailingNodes_ProcessesAllAndSkipsEach(t *testing.T) {
	logger := useRecordingLogger(t)

	unsupportedType := &node.Node{ID: uuid.New(), Type: node.Type("EVM")}
	unsupportedMethod := newPubSubSolanaNode(t)
	nodeConfigManager := &fakeCollectionConfigManager[*node.Node]{result: []*node.Node{unsupportedType, unsupportedMethod}}
	httpClientConfigManager := &fakeConfigManager[*httpclient.HttpClient]{result: &httpclient.HttpClient{}}
	i := newTestNodeInitializer(nodeConfigManager, httpClientConfigManager)

	runners, err := i.Initialize(context.Background())

	require.NoError(t, err)
	assert.Empty(t, runners)
	assert.Equal(t, 2, logger.errorCount())
	assert.Equal(t, 1, httpClientConfigManager.callCount())
}

func TestDefaultNodeInitializer_Initialize_SolanaPollNode_ReturnsSolanaNodeRunner(t *testing.T) {
	n := newPollSolanaNode(t)
	nodeConfigManager := &fakeCollectionConfigManager[*node.Node]{result: []*node.Node{n}}
	httpClient := httpclient.NewHttpClient(10, time.Minute, time.Second, time.Second, time.Second, time.Second, time.Minute, false)
	httpClientConfigManager := &fakeConfigManager[*httpclient.HttpClient]{result: httpClient}

	i := NewDefaultNodeInitializer(
		nodeConfigManager,
		&fakeCollectionConfigManager[*broadcaster.Broadcaster]{},
		&fakeCollectionConfigManager[broadcaster.Configuration]{},
		&fakeCollectionConfigManager[domainfilter.Filter]{},
		httpClientConfigManager,
		fastTriggerRetryConfigManager(),
		&fakeCollectionConfigManager[store.Configuration]{},
		nil,
		nil,
		nil,
		nil,
		retry.NewCustomRetryer(),
		nil,
		fakeTransactionManager{},
		newSolanaLatestBlockStore(),
		newFakeEventStoreStore(),
		eventcodec.NewJSONCodec(),
		newSolanaEventStores(),
		newFilterStores(),
		nil,
		nil,
	)

	runners, err := i.Initialize(context.Background())

	require.NoError(t, err)
	require.Len(t, runners, 1)
	solanaRunner, ok := runners[0].(*DefaultNodeRunner)
	require.True(t, ok)
	assert.Equal(t, n.ID, solanaRunner.GetNode().ID)
	assert.False(t, solanaRunner.IsRunning())
	assert.Equal(t, 1, nodeConfigManager.callCount())
	assert.Equal(t, 1, httpClientConfigManager.callCount())
}

// Both EventRoutingService and EventBroadcasterPermanentTrigger only ever match/produce against
// an in-memory snapshot that an explicit Reload populates — Initialize must call that Reload (via
// addSharedTriggers), or a configured broadcaster+configuration would never actually get used.
// Every fake config manager elsewhere in this file is empty by default, which can't tell "Reload
// was never called" apart from "there's nothing configured"; this test configures real, non-empty
// broadcaster/configuration values and asserts the event actually reaches a Producer.
func TestDefaultNodeInitializer_Initialize_BroadcasterConfigurationLoaded_EventIsProduced(t *testing.T) {
	n := newPollSolanaNode(t)
	nodeConfigManager := &fakeCollectionConfigManager[*node.Node]{result: []*node.Node{n}}
	httpClient := httpclient.NewHttpClient(10, time.Minute, time.Second, time.Second, time.Second, time.Second, time.Minute, false)
	httpClientConfigManager := &fakeConfigManager[*httpclient.HttpClient]{result: httpClient}

	configurationID := uuid.New()
	configuration, err := broadcaster.NewGenericConfiguration(configurationID, broadcaster.TypeHTTP, nil)
	require.NoError(t, err)

	allTarget, err := target.NewAllTarget([]target.Destination{"/events"})
	require.NoError(t, err)
	b, err := broadcaster.NewBroadcaster(uuid.New(), allTarget, configurationID)
	require.NoError(t, err)

	producer := &fakeProducer{supports: broadcaster.TypeHTTP}
	eventStoreStore := newFakeEventStoreStore()

	i := NewDefaultNodeInitializer(
		nodeConfigManager,
		&fakeCollectionConfigManager[*broadcaster.Broadcaster]{result: []*broadcaster.Broadcaster{b}},
		&fakeCollectionConfigManager[broadcaster.Configuration]{result: []broadcaster.Configuration{configuration}},
		&fakeCollectionConfigManager[domainfilter.Filter]{},
		httpClientConfigManager,
		fastTriggerRetryConfigManager(),
		&fakeCollectionConfigManager[store.Configuration]{},
		nil,
		[]broadcast.Producer{producer},
		nil,
		nil,
		retry.NewCustomRetryer(),
		nil,
		fakeTransactionManager{},
		newSolanaLatestBlockStore(),
		eventStoreStore,
		eventcodec.NewJSONCodec(),
		newSolanaEventStores(),
		newFilterStores(),
		nil,
		nil,
	)

	runners, err := i.Initialize(context.Background())
	require.NoError(t, err)
	require.Len(t, runners, 1)
	solanaRunner, ok := runners[0].(*DefaultNodeRunner)
	require.True(t, ok)

	blockEvent, err := event.NewSolanaBlockEvent(n.ID, 1, "hash", nil, nil)
	require.NoError(t, err)
	require.NoError(t, solanaRunner.GetDispatcher().Dispatch(context.Background(), blockEvent))

	assert.Equal(t, 1, producer.producedCount())
	// The event went through the outbox, and every consumer the dispatcher ran
	// synchronously was marked as succeeded.
	stored, ok := eventStoreStore.record(blockEvent.EventID())
	require.True(t, ok, "the dispatched event must be stored")
	require.NotEmpty(t, stored.EventConsumers)
	for _, c := range stored.EventConsumers {
		assert.Equal(t, eventstore.Succeeded, c.Status, "consumer %s", c.Type)
	}
}

// A node configured with FINALIZED must read the chain at "finalized" and stamp its contract events
// FINALIZED — i.e. Initialize threads n.GetCommitment into both the RPC interactor and the block
// processor trigger, rather than either falling back to a default.
func TestDefaultNodeInitializer_Initialize_FinalizedNode_ReadsAndStampsFinalized(t *testing.T) {
	httpClient := httpclient.NewHttpClient(10, time.Minute, time.Second, time.Second, time.Second, time.Second, time.Minute, false)

	// initialize wires n with filters and, when producer is non-nil, an HTTP broadcaster targeting
	// every event that producer receives.
	initialize := func(t *testing.T, n *node.Node, filters []domainfilter.Filter, producer *fakeProducer) *DefaultNodeRunner {
		t.Helper()
		var (
			broadcasters   []*broadcaster.Broadcaster
			configurations []broadcaster.Configuration
			producers      []broadcast.Producer
		)
		if producer != nil {
			configurationID := uuid.New()
			configuration, err := broadcaster.NewGenericConfiguration(configurationID, broadcaster.TypeHTTP, nil)
			require.NoError(t, err)
			allTarget, err := target.NewAllTarget([]target.Destination{"/events"})
			require.NoError(t, err)
			b, err := broadcaster.NewBroadcaster(uuid.New(), allTarget, configurationID)
			require.NoError(t, err)
			broadcasters = []*broadcaster.Broadcaster{b}
			configurations = []broadcaster.Configuration{configuration}
			producers = []broadcast.Producer{producer}
		}
		i := NewDefaultNodeInitializer(
			&fakeCollectionConfigManager[*node.Node]{result: []*node.Node{n}},
			&fakeCollectionConfigManager[*broadcaster.Broadcaster]{result: broadcasters},
			&fakeCollectionConfigManager[broadcaster.Configuration]{result: configurations},
			&fakeCollectionConfigManager[domainfilter.Filter]{result: filters},
			&fakeConfigManager[*httpclient.HttpClient]{result: httpClient},
			fastTriggerRetryConfigManager(),
			&fakeCollectionConfigManager[store.Configuration]{},
			nil,
			producers,
			fakeDecoder{},
			nil,
			retry.NewCustomRetryer(),
			nil,
			fakeTransactionManager{},
			newSolanaLatestBlockStore(),
			newFakeEventStoreStore(),
			eventcodec.NewJSONCodec(),
			newSolanaEventStores(),
			newFilterStores(),
			nil,
			nil,
		)
		runners, err := i.Initialize(context.Background())
		require.NoError(t, err)
		require.Len(t, runners, 1)
		runner, ok := runners[0].(*DefaultNodeRunner)
		require.True(t, ok)
		return runner
	}

	t.Run("RPCReadsAtFinalized", func(t *testing.T) {
		var mu sync.Mutex
		commitments := make(map[string]any)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				Method string `json:"method"`
				Params []any  `json:"params"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			// The commitment lives in the params' config object; getBlock's other param is the slot.
			mu.Lock()
			for _, p := range req.Params {
				if config, ok := p.(map[string]any); ok {
					commitments[req.Method] = config["commitment"]
				}
			}
			mu.Unlock()

			switch req.Method {
			case "getSlot":
				_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":100}`))
			default:
				// -32007 is errCodeSlotSkipped (core/infrastructure/solana/errors.go): the slot
				// processor treats it as a clean no-op, so no block fixture is needed.
				_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"error":{"code":-32007,"message":"slot skipped"}}`))
			}
		}))
		t.Cleanup(server.Close)

		n := newPollSolanaNodeAt(t, server.URL, common.CommitmentFinalized)
		runner := initialize(t, n, nil, nil)

		slotEvent, err := event.NewSlotEvent(n.ID, 10, time.Now())
		require.NoError(t, err)
		_ = runner.GetDispatcher().Dispatch(context.Background(), slotEvent)

		mu.Lock()
		defer mu.Unlock()
		assert.Equal(t, "finalized", commitments["getBlock"])
	})

	t.Run("ContractEventStampedFinalized", func(t *testing.T) {
		// A block event is dispatched directly, bypassing the slot processor, so the endpoint is
		// never called.
		n := newPollSolanaNodeAt(t, "https://api.mainnet-beta.solana.com", common.CommitmentFinalized)

		spec, err := solana.NewAnchorSpecification(solana.AnchorSourceInstruction, nil, nil, "EventName", nil)
		require.NoError(t, err)
		filterName, err := domainfilter.NewName("test-filter")
		require.NoError(t, err)
		programID := "prog"
		eventFilter, err := domainfilter.NewEventFilter(uuid.New(), filterName, n.ID, domainfilter.ScopeContract, &programID, spec, nil, nil)
		require.NoError(t, err)

		producer := &fakeProducer{supports: broadcaster.TypeHTTP}
		runner := initialize(t, n, []domainfilter.Filter{eventFilter}, producer)

		// A successful transaction, so the transaction processor never loads the (nil) program
		// error registry.
		tx, err := event.NewSolanaTransaction(n.ID, "sig", 1, []event.InstructionData{
			{ProgramID: "prog", Data: []byte{1}, Accounts: []string{"acc"}},
		}, nil, nil, nil)
		require.NoError(t, err)
		blockEvent, err := event.NewSolanaBlockEvent(n.ID, 1, "hash", nil, []event.SolanaTransaction{tx})
		require.NoError(t, err)
		_ = runner.GetDispatcher().Dispatch(context.Background(), blockEvent)

		var contractEvents []event.SolanaContractEvent
		for _, e := range producer.producedEvents() {
			if contractEvent, ok := e.(event.SolanaContractEvent); ok {
				contractEvents = append(contractEvents, contractEvent)
			}
		}
		require.Len(t, contractEvents, 1)
		assert.Equal(t, common.CommitmentFinalized, contractEvents[0].Commitment())
	})
}

func TestDefaultNodeInitializer_Initialize_SolanaGrpcNode_ReturnsRunnerWithGrpcSubscriber(t *testing.T) {
	n := newGrpcSolanaNode(t)
	nodeConfigManager := &fakeCollectionConfigManager[*node.Node]{result: []*node.Node{n}}
	httpClientConfigManager := &fakeConfigManager[*httpclient.HttpClient]{result: &httpclient.HttpClient{}}
	factory := &fakeTransactionInteractorFactory{interactor: newFakeTransactionInteractor()}

	i := NewDefaultNodeInitializer(
		nodeConfigManager,
		&fakeCollectionConfigManager[*broadcaster.Broadcaster]{},
		&fakeCollectionConfigManager[broadcaster.Configuration]{},
		&fakeCollectionConfigManager[domainfilter.Filter]{},
		httpClientConfigManager,
		fastTriggerRetryConfigManager(),
		&fakeCollectionConfigManager[store.Configuration]{},
		nil,
		nil,
		nil,
		factory,
		retry.NewCustomRetryer(),
		nil,
		fakeTransactionManager{},
		newSolanaLatestBlockStore(),
		newFakeEventStoreStore(),
		eventcodec.NewJSONCodec(),
		newSolanaEventStores(),
		newFilterStores(),
		nil,
		nil,
	)

	runners, err := i.Initialize(context.Background())

	require.NoError(t, err)
	require.Len(t, runners, 1)
	solanaRunner, ok := runners[0].(*DefaultNodeRunner)
	require.True(t, ok)
	assert.Equal(t, n.ID, solanaRunner.GetNode().ID)
	assert.False(t, solanaRunner.IsRunning())
	assert.IsType(t, &subscription.SolanaGrpcTransactionSubscriber{}, solanaRunner.GetSusbcriber())
	require.Len(t, factory.nodes, 1, "the factory builds one interactor per GRPC node")
	assert.Same(t, n, factory.nodes[0])
}

func TestDefaultNodeInitializer_Initialize_SolanaGrpcNode_FactoryError_LogsAndSkipsNode(t *testing.T) {
	logger := useRecordingLogger(t)

	n := newGrpcSolanaNode(t)
	nodeConfigManager := &fakeCollectionConfigManager[*node.Node]{result: []*node.Node{n}}
	httpClientConfigManager := &fakeConfigManager[*httpclient.HttpClient]{result: &httpclient.HttpClient{}}
	factory := &fakeTransactionInteractorFactory{err: errors.New("boom")}

	i := NewDefaultNodeInitializer(
		nodeConfigManager,
		&fakeCollectionConfigManager[*broadcaster.Broadcaster]{},
		&fakeCollectionConfigManager[broadcaster.Configuration]{},
		&fakeCollectionConfigManager[domainfilter.Filter]{},
		httpClientConfigManager,
		fastTriggerRetryConfigManager(),
		&fakeCollectionConfigManager[store.Configuration]{},
		nil,
		nil,
		nil,
		factory,
		retry.NewCustomRetryer(),
		nil,
		fakeTransactionManager{},
		newSolanaLatestBlockStore(),
		newFakeEventStoreStore(),
		eventcodec.NewJSONCodec(),
		newSolanaEventStores(),
		newFilterStores(),
		nil,
		nil,
	)

	runners, err := i.Initialize(context.Background())

	require.NoError(t, err)
	assert.Empty(t, runners)
	assert.Equal(t, 1, logger.errorCount())
	assert.Len(t, factory.nodes, 1)
}

func TestDefaultNodeInitializer_Initialize_PollNode_DoesNotUseTransactionInteractorFactory(t *testing.T) {
	n := newPollSolanaNode(t)
	httpClient := httpclient.NewHttpClient(10, time.Minute, time.Second, time.Second, time.Second, time.Second, time.Minute, false)
	factory := &fakeTransactionInteractorFactory{interactor: newFakeTransactionInteractor()}

	i := NewDefaultNodeInitializer(
		&fakeCollectionConfigManager[*node.Node]{result: []*node.Node{n}},
		&fakeCollectionConfigManager[*broadcaster.Broadcaster]{},
		&fakeCollectionConfigManager[broadcaster.Configuration]{},
		&fakeCollectionConfigManager[domainfilter.Filter]{},
		&fakeConfigManager[*httpclient.HttpClient]{result: httpClient},
		fastTriggerRetryConfigManager(),
		&fakeCollectionConfigManager[store.Configuration]{},
		nil,
		nil,
		nil,
		factory,
		retry.NewCustomRetryer(),
		nil,
		fakeTransactionManager{},
		newSolanaLatestBlockStore(),
		newFakeEventStoreStore(),
		eventcodec.NewJSONCodec(),
		newSolanaEventStores(),
		newFilterStores(),
		nil,
		nil,
	)

	runners, err := i.Initialize(context.Background())

	require.NoError(t, err)
	require.Len(t, runners, 1)
	assert.Empty(t, factory.nodes)
}

// A GRPC node's runner subscribes through the factory's interactor to the
// addresses of the node's filters, and a transaction received on that
// subscription reaches a broadcaster as a SolanaTransactionEvent: i.e. the
// subscriber, the transaction processor and the broadcaster trigger are all
// wired to the same dispatcher.
func TestDefaultNodeInitializer_Initialize_SolanaGrpcNode_SubscribedTransactionIsBroadcast(t *testing.T) {
	n := newGrpcSolanaNode(t)
	httpClient := httpclient.NewHttpClient(10, time.Minute, time.Second, time.Second, time.Second, time.Second, time.Minute, false)

	filterName, err := domainfilter.NewName("tx-filter")
	require.NoError(t, err)
	txFilter, err := domainfilter.NewTransactionFilter(uuid.New(), filterName, n.ID, domainfilter.IdentifierTypeAddresses, []string{"acc-1"}, nil)
	require.NoError(t, err)

	configurationID := uuid.New()
	configuration, err := broadcaster.NewGenericConfiguration(configurationID, broadcaster.TypeHTTP, nil)
	require.NoError(t, err)
	allTarget, err := target.NewAllTarget([]target.Destination{"/events"})
	require.NoError(t, err)
	b, err := broadcaster.NewBroadcaster(uuid.New(), allTarget, configurationID)
	require.NoError(t, err)
	producer := &fakeProducer{supports: broadcaster.TypeHTTP}

	txInteractor := newFakeTransactionInteractor()
	i := NewDefaultNodeInitializer(
		&fakeCollectionConfigManager[*node.Node]{result: []*node.Node{n}},
		&fakeCollectionConfigManager[*broadcaster.Broadcaster]{result: []*broadcaster.Broadcaster{b}},
		&fakeCollectionConfigManager[broadcaster.Configuration]{result: []broadcaster.Configuration{configuration}},
		&fakeCollectionConfigManager[domainfilter.Filter]{result: []domainfilter.Filter{txFilter}},
		&fakeConfigManager[*httpclient.HttpClient]{result: httpClient},
		fastTriggerRetryConfigManager(),
		&fakeCollectionConfigManager[store.Configuration]{},
		nil,
		[]broadcast.Producer{producer},
		fakeDecoder{},
		&fakeTransactionInteractorFactory{interactor: txInteractor},
		retry.NewCustomRetryer(),
		nil,
		fakeTransactionManager{},
		newSolanaLatestBlockStore(),
		newFakeEventStoreStore(),
		eventcodec.NewJSONCodec(),
		newSolanaEventStores(),
		newFilterStores(),
		nil,
		nil,
	)

	runners, err := i.Initialize(context.Background())
	require.NoError(t, err)
	require.Len(t, runners, 1)

	ctx, cancel := context.WithCancel(context.Background())
	// Wait for the subscriber goroutine to exit, so it doesn't outlive the test
	// and race with the next test swapping the default logger.
	t.Cleanup(func() {
		cancel()
		select {
		case <-txInteractor.closed:
		case <-time.After(5 * time.Second):
			t.Error("the subscriber goroutine did not exit after the context was cancelled")
		}
	})
	require.NoError(t, runners[0].Run(ctx))

	require.Eventually(t, func() bool { return len(txInteractor.subscribedAddresses()) == 1 }, 5*time.Second, 10*time.Millisecond,
		"the subscriber never subscribed through the factory's interactor")
	assert.Equal(t, []string{"acc-1"}, txInteractor.subscribedAddresses()[0])

	// A successful transaction, so the transaction processor never loads the (nil) program
	// error registry.
	txInteractor.txChan <- block.SolanaSubscriptionTransaction{
		Slot: 7,
		Transaction: block.SolanaTransaction{
			Signature: "sig",
			Accounts:  []string{"acc-1"},
		},
	}

	var transactionEvents []event.SolanaTransactionEvent
	require.Eventually(t, func() bool {
		transactionEvents = transactionEvents[:0]
		for _, e := range producer.producedEvents() {
			if txEvent, ok := e.(event.SolanaTransactionEvent); ok {
				transactionEvents = append(transactionEvents, txEvent)
			}
		}
		return len(transactionEvents) > 0
	}, 5*time.Second, 10*time.Millisecond, "the subscribed transaction was never broadcast")
	require.Len(t, transactionEvents, 1)
	assert.Equal(t, "sig", transactionEvents[0].Signature())
	assert.Equal(t, uint64(7), transactionEvents[0].Slot())
	assert.Equal(t, n.ID, transactionEvents[0].NodeID())
}

func TestDefaultNodeInitializer_Initialize_SolanaGrpcNodeWithBackfillRpc_ReadsBackfilledSlotsFromBackfillRpc(t *testing.T) {
	var mu sync.Mutex
	var methods []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method string `json:"method"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		mu.Lock()
		methods = append(methods, req.Method)
		mu.Unlock()
		switch req.Method {
		case "getSlot":
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":100}`))
		default:
			// -32007 is errCodeSlotSkipped: the slot processor treats it as a clean no-op.
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"error":{"code":-32007,"message":"slot skipped"}}`))
		}
	}))
	t.Cleanup(server.Close)

	n := newGrpcSolanaNodeWithBackfillRpc(t, server.URL)
	i := NewDefaultNodeInitializer(
		&fakeCollectionConfigManager[*node.Node]{result: []*node.Node{n}},
		&fakeCollectionConfigManager[*broadcaster.Broadcaster]{},
		&fakeCollectionConfigManager[broadcaster.Configuration]{},
		&fakeCollectionConfigManager[domainfilter.Filter]{},
		&fakeConfigManager[*httpclient.HttpClient]{result: &httpclient.HttpClient{}},
		fastTriggerRetryConfigManager(),
		&fakeCollectionConfigManager[store.Configuration]{},
		nil,
		nil,
		nil,
		&fakeTransactionInteractorFactory{interactor: newFakeTransactionInteractor()},
		retry.NewCustomRetryer(),
		nil,
		fakeTransactionManager{},
		newSolanaLatestBlockStore(),
		newFakeEventStoreStore(),
		eventcodec.NewJSONCodec(),
		newSolanaEventStores(),
		newFilterStores(),
		nil,
		nil,
	)

	runners, err := i.Initialize(context.Background())
	require.NoError(t, err)
	require.Len(t, runners, 1)
	runner, ok := runners[0].(*DefaultNodeRunner)
	require.True(t, ok)

	// The backfill dispatches slot events; the slot processor must read their blocks from the backfill RPC
	slotEvent, err := event.NewSlotEvent(n.ID, 10, time.Now())
	require.NoError(t, err)
	_ = runner.GetDispatcher().Dispatch(context.Background(), slotEvent)

	mu.Lock()
	defer mu.Unlock()
	assert.Contains(t, methods, "getBlock")
}

func TestDefaultNodeInitializer_Initialize_TriggerRetryLoadError_Propagates(t *testing.T) {
	loadErr := errors.New("boom")
	i := newTestNodeInitializer(&fakeCollectionConfigManager[*node.Node]{}, &fakeConfigManager[*httpclient.HttpClient]{result: &httpclient.HttpClient{}})
	i.triggerRetryConfigManager = &fakeConfigManager[*retry.TriggerPolicies]{err: loadErr}

	runners, err := i.Initialize(context.Background())

	assert.ErrorIs(t, err, loadErr)
	assert.Nil(t, runners)
}

// rpcServer answers every JSON-RPC call with handle(method, call number of
// that method, starting at 1) and counts the calls per method.
type rpcServer struct {
	mu     sync.Mutex
	calls  map[string]int
	handle func(method string, call int) string
}

func newRPCServer(t *testing.T, handle func(method string, call int) string) (*rpcServer, string) {
	t.Helper()
	s := &rpcServer{calls: map[string]int{}, handle: handle}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method string `json:"method"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.mu.Lock()
		s.calls[req.Method]++
		call := s.calls[req.Method]
		s.mu.Unlock()
		_, _ = w.Write([]byte(s.handle(req.Method, call)))
	}))
	t.Cleanup(server.Close)
	return s, server.URL
}

func (s *rpcServer) callCount(method string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls[method]
}

func newPollInitializer(n *node.Node, triggerRetry *retry.TriggerPolicies) *DefaultNodeInitializer {
	httpClient := httpclient.NewHttpClient(10, time.Minute, time.Second, time.Second, time.Second, time.Second, time.Minute, false)
	return NewDefaultNodeInitializer(
		&fakeCollectionConfigManager[*node.Node]{result: []*node.Node{n}},
		&fakeCollectionConfigManager[*broadcaster.Broadcaster]{},
		&fakeCollectionConfigManager[broadcaster.Configuration]{},
		&fakeCollectionConfigManager[domainfilter.Filter]{},
		&fakeConfigManager[*httpclient.HttpClient]{result: httpClient},
		&fakeConfigManager[*retry.TriggerPolicies]{result: triggerRetry},
		&fakeCollectionConfigManager[store.Configuration]{},
		nil,
		nil,
		fakeDecoder{},
		nil,
		retry.NewCustomRetryer(),
		nil,
		fakeTransactionManager{},
		newSolanaLatestBlockStore(),
		newFakeEventStoreStore(),
		eventcodec.NewJSONCodec(),
		newSolanaEventStores(),
		newFilterStores(),
		nil,
		nil,
	)
}

// newAsyncPollSolanaNodeAt is newPollSolanaNodeAt with asynchronous
// processing, and the event store and janitor it then requires.
func newAsyncPollSolanaNodeAt(t *testing.T, url string) *node.Node {
	t.Helper()
	n := newPollSolanaNodeAt(t, url, "")
	method, err := node.NewPollBlockSubscriptionMethodConfiguration(time.Second, 0)
	require.NoError(t, err)
	subscriptionConfig, err := node.NewSubscriptionConfiguration(method, 0, true)
	require.NoError(t, err)
	eventStore, err := node.NewEventStore(time.Second, 10)
	require.NoError(t, err)
	janitor, err := node.NewJanitor(time.Minute, time.Second)
	require.NoError(t, err)
	n, err = node.NewSolanaNode(n.ID, n.Name, n.Connection, subscriptionConfig, n.Commitment, nil, eventStore, janitor)
	require.NoError(t, err)
	return n
}

// slotRetryPolicies gives every trigger a single attempt but the slot
// processor two.
func slotRetryPolicies(t *testing.T) *retry.TriggerPolicies {
	t.Helper()
	single := &retry.TriggerPolicy{RetryConfiguration: common.RetryConfiguration{MaxRetries: 1, InitialDelay: time.Second, MaxDelay: time.Second, Multiplier: 1}}
	slotProcessor := &retry.TriggerPolicy{RetryConfiguration: common.RetryConfiguration{MaxRetries: 2, InitialDelay: time.Second, MaxDelay: time.Second, Multiplier: 1}}
	triggerRetry, err := retry.NewTriggerPolicies(single, map[retry.TriggerName]*retry.TriggerPolicy{retry.TriggerNameSlotProcessor: slotProcessor})
	require.NoError(t, err)
	return triggerRetry
}

// blockNotAvailableOnce answers the first getBlock with a retryable error and
// every other call with a skipped slot.
func blockNotAvailableOnce(method string, call int) string {
	if method == "getBlock" && call == 1 {
		// -32004 is errCodeBlockNotAvailable: retryable.
		return `{"jsonrpc":"2.0","id":1,"error":{"code":-32004,"message":"block not available"}}`
	}
	// -32007 is errCodeSlotSkipped: the slot processor treats it as a clean no-op.
	return `{"jsonrpc":"2.0","id":1,"error":{"code":-32007,"message":"slot skipped"}}`
}

// registeredTriggers returns every trigger the runner's dispatcher registered,
// as seen for any event type the node handles.
func registeredTriggers(t *testing.T, r NodeRunner, nodeID uuid.UUID) []trigger.Trigger {
	t.Helper()
	slotEvent, err := event.NewSlotEvent(nodeID, 10, time.Now())
	require.NoError(t, err)
	blockEvent, err := event.NewSolanaBlockEvent(nodeID, 10, "hash", nil, nil)
	require.NoError(t, err)
	var out []trigger.Trigger
	d := r.(*DefaultNodeRunner).GetDispatcher()
	for _, e := range []event.Event{slotEvent, blockEvent} {
		for _, tr := range d.EventTriggers(e) {
			out = append(out, tr)
		}
	}
	return out
}

// With async processing, every trigger is wrapped in a RetryablePermanentTrigger.
func TestDefaultNodeInitializer_Initialize_AsyncProcessing_WrapsTriggersInRetryable(t *testing.T) {
	n := newAsyncPollSolanaNodeAt(t, "https://api.mainnet-beta.solana.com")

	runners, err := newPollInitializer(n, slotRetryPolicies(t)).Initialize(context.Background())
	require.NoError(t, err)
	require.Len(t, runners, 1)

	triggers := registeredTriggers(t, runners[0], n.ID)
	require.NotEmpty(t, triggers)
	for _, tr := range triggers {
		assert.IsType(t, &trigger.RetryablePermanentTrigger{}, tr)
	}
}

// With sync processing, no trigger is wrapped in a RetryablePermanentTrigger.
func TestDefaultNodeInitializer_Initialize_SyncProcessing_DoesNotWrapTriggers(t *testing.T) {
	n := newPollSolanaNodeAt(t, "https://api.mainnet-beta.solana.com", "")

	runners, err := newPollInitializer(n, slotRetryPolicies(t)).Initialize(context.Background())
	require.NoError(t, err)
	require.Len(t, runners, 1)

	triggers := registeredTriggers(t, runners[0], n.ID)
	require.NotEmpty(t, triggers)
	for _, tr := range triggers {
		_, retryable := tr.(*trigger.RetryablePermanentTrigger)
		assert.False(t, retryable, "%T must not be wrapped", tr)
	}
}

// With async processing, the slot processor is wrapped with its own retry
// policy: a block that isn't available yet is asked for again instead of
// being dropped. Async dispatch only stores the event for the relay, so the
// registered trigger is run directly, as the relay would.
func TestDefaultNodeInitializer_Initialize_AsyncProcessing_SlotProcessorRetriedWithItsOwnPolicy(t *testing.T) {
	rpc, url := newRPCServer(t, blockNotAvailableOnce)
	n := newAsyncPollSolanaNodeAt(t, url)

	runners, err := newPollInitializer(n, slotRetryPolicies(t)).Initialize(context.Background())
	require.NoError(t, err)
	require.Len(t, runners, 1)
	slotEvent, err := event.NewSlotEvent(n.ID, 10, time.Now())
	require.NoError(t, err)
	slotProcessor, ok := runners[0].(*DefaultNodeRunner).GetDispatcher().EventTriggers(slotEvent)["slotprocessor.SlotProcessorPermanentTrigger"]
	require.True(t, ok, "the slot processor handles slot events")

	require.NoError(t, slotProcessor.Process(context.Background(), slotEvent))

	assert.Equal(t, 2, rpc.callCount("getBlock"))
}

// With sync processing, the slot processor is not retried: the configured
// policy is ignored and the first failure ends the dispatch.
func TestDefaultNodeInitializer_Initialize_SyncProcessing_SlotProcessorNotRetried(t *testing.T) {
	rpc, url := newRPCServer(t, blockNotAvailableOnce)
	n := newPollSolanaNodeAt(t, url, "")

	runners, err := newPollInitializer(n, slotRetryPolicies(t)).Initialize(context.Background())
	require.NoError(t, err)
	require.Len(t, runners, 1)
	slotEvent, err := event.NewSlotEvent(n.ID, 10, time.Now())
	require.NoError(t, err)

	err = runners[0].(*DefaultNodeRunner).GetDispatcher().Dispatch(context.Background(), slotEvent)

	require.Error(t, err)
	assert.Equal(t, 1, rpc.callCount("getBlock"))
}

// The poll subscriber always retries with common.InfiniteRetries: even with a
// connection that allows a single attempt, a failing getSlot is attempted
// again after the connection's 1s delay.
func TestDefaultNodeInitializer_Initialize_PollSubscriberRetriesIndefinitely(t *testing.T) {
	rpc, url := newRPCServer(t, func(string, int) string {
		return `{"jsonrpc":"2.0","id":1,"error":{"code":-32603,"message":"internal error"}}`
	})
	endpoint, err := common.NewConnectionEndpointFromURL(url)
	require.NoError(t, err)
	singleAttempt, err := common.NewRetryConfiguration(1, time.Second, time.Second, 1)
	require.NoError(t, err)
	n := newPollSolanaNodeAt(t, url, "")
	n.Connection, err = common.NewHttpConnection(endpoint, singleAttempt, nil)
	require.NoError(t, err)

	runners, err := newPollInitializer(n, &retry.TriggerPolicies{Default: &retry.TriggerPolicy{RetryConfiguration: *common.DefaultRetryConfiguration()}}).Initialize(context.Background())
	require.NoError(t, err)
	require.Len(t, runners, 1)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	require.NoError(t, runners[0].Run(ctx))

	require.Eventually(t, func() bool { return rpc.callCount("getSlot") > 0 }, time.Second, 10*time.Millisecond)
	calls := rpc.callCount("getSlot")
	assert.Eventually(t, func() bool { return rpc.callCount("getSlot") > calls }, 2*time.Second, 10*time.Millisecond)
}

// A POLL node with a rateLimit has its RPC calls checked against it: with one
// getSlot per minute, the subscriber's retry of a failing getSlot (1s delay,
// see TestDefaultNodeInitializer_Initialize_PollSubscriberRetriesIndefinitely)
// waits for the bucket instead of reaching the node again.
func TestDefaultNodeInitializer_Initialize_PollNodeWithRateLimit_LimitsRPCCalls(t *testing.T) {
	rpc, url := newRPCServer(t, func(string, int) string {
		return `{"jsonrpc":"2.0","id":1,"error":{"code":-32603,"message":"internal error"}}`
	})
	endpoint, err := common.NewConnectionEndpointFromURL(url)
	require.NoError(t, err)
	bucket, err := common.NewRateLimitBucket("SLOTS", 1, []string{"getSlot"}, false)
	require.NoError(t, err)
	rateLimit, err := common.NewRateLimitConfiguration("", "", 0, []common.RateLimitBucket{bucket})
	require.NoError(t, err)
	n := newPollSolanaNodeAt(t, url, "")
	n.Connection, err = common.NewHttpConnection(endpoint, common.DefaultRetryConfiguration(), rateLimit)
	require.NoError(t, err)

	runners, err := newPollInitializer(n, &retry.TriggerPolicies{Default: &retry.TriggerPolicy{RetryConfiguration: *common.DefaultRetryConfiguration()}}).Initialize(context.Background())
	require.NoError(t, err)
	require.Len(t, runners, 1)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	require.NoError(t, runners[0].Run(ctx))

	require.Eventually(t, func() bool { return rpc.callCount("getSlot") == 1 }, time.Second, 10*time.Millisecond)
	assert.Never(t, func() bool { return rpc.callCount("getSlot") > 1 }, 2500*time.Millisecond, 50*time.Millisecond)
}
