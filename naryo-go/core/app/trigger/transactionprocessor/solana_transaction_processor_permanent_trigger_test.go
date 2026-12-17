//go:build test

package transactionprocessor

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/trigger"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
)

// --- stubs ---

type stubEvent struct{}

func (stubEvent) EventID() uuid.UUID    { return uuid.New() }
func (stubEvent) EventType() event.Type { return event.TypeSlot }
func (stubEvent) NodeID() uuid.UUID     { return uuid.Nil }

// fakeFilterConfigurationManager is a hand-written test double for
// configurationmanager.FilterConfigurationManager.
type fakeFilterConfigurationManager struct {
	filters    []filter.Filter
	err        error
	loadCalled bool
}

func (m *fakeFilterConfigurationManager) Load(context.Context) ([]filter.Filter, error) {
	m.loadCalled = true
	if m.err != nil {
		return nil, m.err
	}
	return m.filters, nil
}

// fakeProgramErrorRegistryConfigurationManager is a hand-written test double
// for configurationmanager.ProgramErrorRegistryConfigurationManager.
type fakeProgramErrorRegistryConfigurationManager struct {
	registry event.ProgramErrorRegistry
	err      error
}

func (m *fakeProgramErrorRegistryConfigurationManager) Load(context.Context) (event.ProgramErrorRegistry, error) {
	if m.err != nil {
		return nil, m.err
	}
	return m.registry, nil
}

// fakeDispatcher is a hand-written test double for dispatch.Dispatcher.
type fakeDispatcher struct {
	dispatched []event.Event
}

func (d *fakeDispatcher) Dispatch(_ context.Context, e event.Event) error {
	d.dispatched = append(d.dispatched, e)
	return nil
}

func (d *fakeDispatcher) AddTrigger(trigger.Trigger) {}

// EventTriggers and DecodeEvent are not used by these tests.
func (d *fakeDispatcher) EventTriggers(event.Event) map[string]trigger.Trigger { return nil }
func (d *fakeDispatcher) DecodeEvent(eventType string, _ []byte) (event.Event, error) {
	return nil, errors.New("fakeDispatcher: DecodeEvent not supported: " + eventType)
}

// --- helpers ---

func mustFilterName(t *testing.T, value string) filter.Name {
	t.Helper()
	name, err := filter.NewName(value)
	require.NoError(t, err)
	return name
}

func mustTransactionFilter(t *testing.T, nodeID uuid.UUID, identifierType filter.IdentifierType, values ...string) *filter.TransactionFilter {
	t.Helper()
	tf, err := filter.NewTransactionFilter(uuid.New(), mustFilterName(t, "test-filter"), nodeID, identifierType, values, nil)
	require.NoError(t, err)
	return tf
}

func mustSolanaTransaction(t *testing.T, nodeID uuid.UUID, signature string) event.SolanaTransaction {
	t.Helper()
	tx, err := event.NewSolanaTransaction(nodeID, signature, 42, nil, nil, nil, nil)
	require.NoError(t, err)
	return tx
}

func mustSolanaTransactionWithAccounts(t *testing.T, nodeID uuid.UUID, signature string, accounts []string) event.SolanaTransaction {
	t.Helper()
	tx, err := event.NewSolanaTransaction(nodeID, signature, 42, nil, accounts, nil, nil)
	require.NoError(t, err)
	return tx
}

func mustSolanaTransactionWithErr(t *testing.T, nodeID uuid.UUID, signature string, errPayload string) event.SolanaTransaction {
	t.Helper()
	tx, err := event.NewSolanaTransaction(nodeID, signature, 42, nil, nil, nil, &errPayload)
	require.NoError(t, err)
	return tx
}

func mustSolanaBlockEvent(t *testing.T, nodeID uuid.UUID, transactions []event.SolanaTransaction) event.SolanaBlockEvent {
	t.Helper()
	b, err := event.NewSolanaBlockEvent(nodeID, 42, "hash", nil, transactions)
	require.NoError(t, err)
	return b
}

func mustSolanaRawTransactionEvent(t *testing.T, nodeID uuid.UUID, signature string, accounts []string, errPayload *string) event.SolanaRawTransactionEvent {
	t.Helper()
	tx, err := event.NewSolanaRawTransactionEvent(nodeID, signature, 42, nil, accounts, nil, errPayload)
	require.NoError(t, err)
	return tx
}

// --- tests ---

func TestSolanaTransactionProcessorPermanentTrigger_Process_DispatchesMatchingTransaction(t *testing.T) {
	nodeID := uuid.New()
	tx := mustSolanaTransaction(t, nodeID, "sig-123")
	blockEvent := mustSolanaBlockEvent(t, nodeID, []event.SolanaTransaction{tx})

	f := mustTransactionFilter(t, nodeID, filter.IdentifierTypeHash, "sig-123")
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f}}
	dispatcher := &fakeDispatcher{}

	trg := NewSolanaTransactionProcessorPermanentTrigger(filterManager, dispatcher, &fakeProgramErrorRegistryConfigurationManager{}, nil)

	err := trg.Process(context.Background(), blockEvent)

	require.NoError(t, err)
	require.Len(t, dispatcher.dispatched, 1)
	dispatched, ok := dispatcher.dispatched[0].(event.SolanaTransactionEvent)
	require.True(t, ok)
	assert.Equal(t, "sig-123", dispatched.Signature())
}

// A transaction matching several filters is dispatched once, not once per
// filter: the event carries no filter, so further copies would only
// duplicate the same broadcast and store write.
func TestSolanaTransactionProcessorPermanentTrigger_Process_SeveralMatchingFilters_DispatchesOnce(t *testing.T) {
	nodeID := uuid.New()
	tx := mustSolanaTransaction(t, nodeID, "sig-123")
	blockEvent := mustSolanaBlockEvent(t, nodeID, []event.SolanaTransaction{tx})

	f1 := mustTransactionFilter(t, nodeID, filter.IdentifierTypeHash, "sig-123")
	f2 := mustTransactionFilter(t, nodeID, filter.IdentifierTypeHash, "sig-123")
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f1, f2}}
	dispatcher := &fakeDispatcher{}

	trg := NewSolanaTransactionProcessorPermanentTrigger(filterManager, dispatcher, &fakeProgramErrorRegistryConfigurationManager{}, nil)

	err := trg.Process(context.Background(), blockEvent)

	require.NoError(t, err)
	assert.Len(t, dispatcher.dispatched, 1)
}

func TestSolanaTransactionProcessorPermanentTrigger_Process_NoMatch_DoesNotDispatch(t *testing.T) {
	nodeID := uuid.New()
	tx := mustSolanaTransaction(t, nodeID, "sig-123")
	blockEvent := mustSolanaBlockEvent(t, nodeID, []event.SolanaTransaction{tx})

	f := mustTransactionFilter(t, nodeID, filter.IdentifierTypeHash, "sig-other")
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f}}
	dispatcher := &fakeDispatcher{}

	trg := NewSolanaTransactionProcessorPermanentTrigger(filterManager, dispatcher, &fakeProgramErrorRegistryConfigurationManager{}, nil)

	err := trg.Process(context.Background(), blockEvent)

	require.NoError(t, err)
	assert.Empty(t, dispatcher.dispatched)
}

func TestSolanaTransactionProcessorPermanentTrigger_Process_SkipsEmptyBlock(t *testing.T) {
	nodeID := uuid.New()
	blockEvent := mustSolanaBlockEvent(t, nodeID, nil)

	filterManager := &fakeFilterConfigurationManager{}
	trg := NewSolanaTransactionProcessorPermanentTrigger(filterManager, &fakeDispatcher{}, &fakeProgramErrorRegistryConfigurationManager{}, nil)

	err := trg.Process(context.Background(), blockEvent)

	require.NoError(t, err)
	assert.False(t, filterManager.loadCalled, "filters must not be loaded for an empty block")
}

func TestSolanaTransactionProcessorPermanentTrigger_Process_NoActiveFilters_DoesNotDispatch(t *testing.T) {
	nodeID := uuid.New()
	tx := mustSolanaTransaction(t, nodeID, "sig-123")
	blockEvent := mustSolanaBlockEvent(t, nodeID, []event.SolanaTransaction{tx})

	filterManager := &fakeFilterConfigurationManager{}
	dispatcher := &fakeDispatcher{}
	trg := NewSolanaTransactionProcessorPermanentTrigger(filterManager, dispatcher, &fakeProgramErrorRegistryConfigurationManager{}, nil)

	err := trg.Process(context.Background(), blockEvent)

	require.NoError(t, err)
	assert.Empty(t, dispatcher.dispatched)
}

func TestSolanaTransactionProcessorPermanentTrigger_Process_IgnoresFiltersFromOtherNodesAndOtherTypes(t *testing.T) {
	nodeID := uuid.New()
	otherNodeID := uuid.New()
	tx := mustSolanaTransaction(t, nodeID, "sig-123")
	blockEvent := mustSolanaBlockEvent(t, nodeID, []event.SolanaTransaction{tx})

	otherNodeFilter := mustTransactionFilter(t, otherNodeID, filter.IdentifierTypeHash, "sig-123")
	eventFilter, err := filter.NewEventFilter(uuid.New(), mustFilterName(t, "event-filter"), nodeID, filter.ScopeGlobal, nil, stubSpecification{}, nil, nil)
	require.NoError(t, err)
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{otherNodeFilter, eventFilter}}
	dispatcher := &fakeDispatcher{}

	trg := NewSolanaTransactionProcessorPermanentTrigger(filterManager, dispatcher, &fakeProgramErrorRegistryConfigurationManager{}, nil)

	err = trg.Process(context.Background(), blockEvent)

	require.NoError(t, err)
	assert.Empty(t, dispatcher.dispatched)
}

func TestSolanaTransactionProcessorPermanentTrigger_Process_IgnoresUnsupportedEvent(t *testing.T) {
	filterManager := &fakeFilterConfigurationManager{}
	trg := NewSolanaTransactionProcessorPermanentTrigger(filterManager, &fakeDispatcher{}, &fakeProgramErrorRegistryConfigurationManager{}, nil)

	err := trg.Process(context.Background(), stubEvent{})

	require.NoError(t, err)
	assert.False(t, filterManager.loadCalled)
}

func TestSolanaTransactionProcessorPermanentTrigger_Process_AddressesFilter_MatchesWhenAllAccountsPresent(t *testing.T) {
	nodeID := uuid.New()
	tx := mustSolanaTransactionWithAccounts(t, nodeID, "sig-123", []string{"acc-1", "acc-2"})
	blockEvent := mustSolanaBlockEvent(t, nodeID, []event.SolanaTransaction{tx})

	f := mustTransactionFilter(t, nodeID, filter.IdentifierTypeAddresses, "acc-1", "acc-2")
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f}}
	dispatcher := &fakeDispatcher{}

	trg := NewSolanaTransactionProcessorPermanentTrigger(filterManager, dispatcher, &fakeProgramErrorRegistryConfigurationManager{}, nil)

	err := trg.Process(context.Background(), blockEvent)

	require.NoError(t, err)
	assert.Len(t, dispatcher.dispatched, 1)
}

func TestSolanaTransactionProcessorPermanentTrigger_Process_AddressesFilter_NoMatchWhenOneAccountMissing(t *testing.T) {
	nodeID := uuid.New()
	tx := mustSolanaTransactionWithAccounts(t, nodeID, "sig-123", []string{"acc-1"})
	blockEvent := mustSolanaBlockEvent(t, nodeID, []event.SolanaTransaction{tx})

	f := mustTransactionFilter(t, nodeID, filter.IdentifierTypeAddresses, "acc-1", "acc-2")
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f}}
	dispatcher := &fakeDispatcher{}

	trg := NewSolanaTransactionProcessorPermanentTrigger(filterManager, dispatcher, &fakeProgramErrorRegistryConfigurationManager{}, nil)

	err := trg.Process(context.Background(), blockEvent)

	require.NoError(t, err)
	assert.Empty(t, dispatcher.dispatched)
}

func TestSolanaTransactionProcessorPermanentTrigger_Process_FailedTransaction_DecoratesWithDecodedReason(t *testing.T) {
	nodeID := uuid.New()
	tx := mustSolanaTransactionWithErr(t, nodeID, "sig-123", `"AccountInUse"`)
	blockEvent := mustSolanaBlockEvent(t, nodeID, []event.SolanaTransaction{tx})

	f := mustTransactionFilter(t, nodeID, filter.IdentifierTypeHash, "sig-123")
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f}}
	dispatcher := &fakeDispatcher{}

	trg := NewSolanaTransactionProcessorPermanentTrigger(filterManager, dispatcher, &fakeProgramErrorRegistryConfigurationManager{}, nil)

	err := trg.Process(context.Background(), blockEvent)

	require.NoError(t, err)
	require.Len(t, dispatcher.dispatched, 1)
	dispatched, ok := dispatcher.dispatched[0].(event.SolanaTransactionEvent)
	require.True(t, ok)
	require.NotNil(t, dispatched.DecodedReason())
	assert.Equal(t, "AccountInUse", *dispatched.DecodedReason())
}

func TestSolanaTransactionProcessorPermanentTrigger_Process_NonFailedTransaction_DispatchedWithoutDecodedReason(t *testing.T) {
	nodeID := uuid.New()
	tx := mustSolanaTransaction(t, nodeID, "sig-123")
	blockEvent := mustSolanaBlockEvent(t, nodeID, []event.SolanaTransaction{tx})

	f := mustTransactionFilter(t, nodeID, filter.IdentifierTypeHash, "sig-123")
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f}}
	dispatcher := &fakeDispatcher{}

	trg := NewSolanaTransactionProcessorPermanentTrigger(filterManager, dispatcher, &fakeProgramErrorRegistryConfigurationManager{}, nil)

	err := trg.Process(context.Background(), blockEvent)

	require.NoError(t, err)
	require.Len(t, dispatcher.dispatched, 1)
	dispatched, ok := dispatcher.dispatched[0].(event.SolanaTransactionEvent)
	require.True(t, ok)
	assert.Nil(t, dispatched.DecodedReason())
}

func TestSolanaTransactionProcessorPermanentTrigger_Process_RegistryLoadError_ReturnsErrorWithoutDispatching(t *testing.T) {
	nodeID := uuid.New()
	tx := mustSolanaTransactionWithErr(t, nodeID, "sig-123", `{"InstructionError":[0,{"Custom":6002}]}`)
	blockEvent := mustSolanaBlockEvent(t, nodeID, []event.SolanaTransaction{tx})

	f := mustTransactionFilter(t, nodeID, filter.IdentifierTypeHash, "sig-123")
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f}}
	dispatcher := &fakeDispatcher{}
	registryManager := &fakeProgramErrorRegistryConfigurationManager{err: assert.AnError}

	trg := NewSolanaTransactionProcessorPermanentTrigger(filterManager, dispatcher, registryManager, nil)

	err := trg.Process(context.Background(), blockEvent)

	require.ErrorIs(t, err, assert.AnError)
	assert.Empty(t, dispatcher.dispatched)
}

func TestSolanaTransactionProcessorPermanentTrigger_Process_RegistryLoadError_StopsAtFailingTransaction(t *testing.T) {
	nodeID := uuid.New()
	failed := mustSolanaTransactionWithErr(t, nodeID, "sig-123", `{"InstructionError":[0,{"Custom":6002}]}`)
	next := mustSolanaTransaction(t, nodeID, "sig-456")
	blockEvent := mustSolanaBlockEvent(t, nodeID, []event.SolanaTransaction{failed, next})

	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{
		mustTransactionFilter(t, nodeID, filter.IdentifierTypeHash, "sig-123"),
		mustTransactionFilter(t, nodeID, filter.IdentifierTypeHash, "sig-456"),
	}}
	dispatcher := &fakeDispatcher{}
	registryManager := &fakeProgramErrorRegistryConfigurationManager{err: assert.AnError}

	trg := NewSolanaTransactionProcessorPermanentTrigger(filterManager, dispatcher, registryManager, nil)

	err := trg.Process(context.Background(), blockEvent)

	require.ErrorIs(t, err, assert.AnError)
	assert.Empty(t, dispatcher.dispatched, "the transactions after the failing one are not processed")
}

func TestSolanaTransactionProcessorPermanentTrigger_Process_NonFailedTransaction_DoesNotLoadRegistry(t *testing.T) {
	nodeID := uuid.New()
	tx := mustSolanaTransaction(t, nodeID, "sig-123")
	blockEvent := mustSolanaBlockEvent(t, nodeID, []event.SolanaTransaction{tx})

	f := mustTransactionFilter(t, nodeID, filter.IdentifierTypeHash, "sig-123")
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f}}
	dispatcher := &fakeDispatcher{}
	registryManager := &fakeProgramErrorRegistryConfigurationManager{err: assert.AnError}

	trg := NewSolanaTransactionProcessorPermanentTrigger(filterManager, dispatcher, registryManager, nil)

	require.NoError(t, trg.Process(context.Background(), blockEvent), "a broken registry only matters for failed transactions")
	assert.Len(t, dispatcher.dispatched, 1)
}

func TestSolanaTransactionProcessorPermanentTrigger_Supports(t *testing.T) {
	trg := NewSolanaTransactionProcessorPermanentTrigger(&fakeFilterConfigurationManager{}, &fakeDispatcher{}, &fakeProgramErrorRegistryConfigurationManager{}, nil)

	assert.True(t, trg.Supports(mustSolanaBlockEvent(t, uuid.New(), nil)))
	assert.True(t, trg.Supports(mustSolanaRawTransactionEvent(t, uuid.New(), "sig-123", nil, nil)))
	assert.False(t, trg.Supports(stubEvent{}))
}

// --- raw transaction events ---

func TestSolanaTransactionProcessorPermanentTrigger_Process_RawTransaction_DispatchesMatchingTransaction(t *testing.T) {
	nodeID := uuid.New()
	rawTx := mustSolanaRawTransactionEvent(t, nodeID, "sig-123", nil, nil)

	f := mustTransactionFilter(t, nodeID, filter.IdentifierTypeHash, "sig-123")
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f}}
	dispatcher := &fakeDispatcher{}

	trg := NewSolanaTransactionProcessorPermanentTrigger(filterManager, dispatcher, &fakeProgramErrorRegistryConfigurationManager{}, nil)

	err := trg.Process(context.Background(), rawTx)

	require.NoError(t, err)
	require.Len(t, dispatcher.dispatched, 1)
	dispatched, ok := dispatcher.dispatched[0].(event.SolanaTransactionEvent)
	require.True(t, ok, "a raw transaction is dispatched as a SolanaTransactionEvent, got %T", dispatcher.dispatched[0])
	assert.Equal(t, "sig-123", dispatched.Signature())
	assert.Equal(t, nodeID, dispatched.NodeID())
	assert.Equal(t, uint64(42), dispatched.Slot())
}

func TestSolanaTransactionProcessorPermanentTrigger_Process_RawTransaction_SeveralMatchingFilters_DispatchesOnce(t *testing.T) {
	nodeID := uuid.New()
	rawTx := mustSolanaRawTransactionEvent(t, nodeID, "sig-123", nil, nil)

	f1 := mustTransactionFilter(t, nodeID, filter.IdentifierTypeHash, "sig-123")
	f2 := mustTransactionFilter(t, nodeID, filter.IdentifierTypeHash, "sig-123")
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f1, f2}}
	dispatcher := &fakeDispatcher{}

	trg := NewSolanaTransactionProcessorPermanentTrigger(filterManager, dispatcher, &fakeProgramErrorRegistryConfigurationManager{}, nil)

	err := trg.Process(context.Background(), rawTx)

	require.NoError(t, err)
	assert.Len(t, dispatcher.dispatched, 1)
}

func TestSolanaTransactionProcessorPermanentTrigger_Process_RawTransaction_NoMatch_DoesNotDispatch(t *testing.T) {
	nodeID := uuid.New()
	rawTx := mustSolanaRawTransactionEvent(t, nodeID, "sig-123", nil, nil)

	f := mustTransactionFilter(t, nodeID, filter.IdentifierTypeHash, "sig-other")
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f}}
	dispatcher := &fakeDispatcher{}

	trg := NewSolanaTransactionProcessorPermanentTrigger(filterManager, dispatcher, &fakeProgramErrorRegistryConfigurationManager{}, nil)

	err := trg.Process(context.Background(), rawTx)

	require.NoError(t, err)
	assert.True(t, filterManager.loadCalled)
	assert.Empty(t, dispatcher.dispatched)
}

func TestSolanaTransactionProcessorPermanentTrigger_Process_RawTransaction_NoActiveFilters_DoesNotDispatch(t *testing.T) {
	nodeID := uuid.New()
	rawTx := mustSolanaRawTransactionEvent(t, nodeID, "sig-123", nil, nil)

	filterManager := &fakeFilterConfigurationManager{}
	dispatcher := &fakeDispatcher{}
	trg := NewSolanaTransactionProcessorPermanentTrigger(filterManager, dispatcher, &fakeProgramErrorRegistryConfigurationManager{}, nil)

	err := trg.Process(context.Background(), rawTx)

	require.NoError(t, err)
	assert.Empty(t, dispatcher.dispatched)
}

func TestSolanaTransactionProcessorPermanentTrigger_Process_RawTransaction_IgnoresFiltersFromOtherNodesAndOtherTypes(t *testing.T) {
	nodeID := uuid.New()
	otherNodeID := uuid.New()
	rawTx := mustSolanaRawTransactionEvent(t, nodeID, "sig-123", nil, nil)

	otherNodeFilter := mustTransactionFilter(t, otherNodeID, filter.IdentifierTypeHash, "sig-123")
	eventFilter, err := filter.NewEventFilter(uuid.New(), mustFilterName(t, "event-filter"), nodeID, filter.ScopeGlobal, nil, stubSpecification{}, nil, nil)
	require.NoError(t, err)
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{otherNodeFilter, eventFilter}}
	dispatcher := &fakeDispatcher{}

	trg := NewSolanaTransactionProcessorPermanentTrigger(filterManager, dispatcher, &fakeProgramErrorRegistryConfigurationManager{}, nil)

	err = trg.Process(context.Background(), rawTx)

	require.NoError(t, err)
	assert.Empty(t, dispatcher.dispatched)
}

func TestSolanaTransactionProcessorPermanentTrigger_Process_RawTransaction_FilterLoadError_ReturnsError(t *testing.T) {
	nodeID := uuid.New()
	rawTx := mustSolanaRawTransactionEvent(t, nodeID, "sig-123", nil, nil)

	filterManager := &fakeFilterConfigurationManager{err: assert.AnError}
	dispatcher := &fakeDispatcher{}
	trg := NewSolanaTransactionProcessorPermanentTrigger(filterManager, dispatcher, &fakeProgramErrorRegistryConfigurationManager{}, nil)

	err := trg.Process(context.Background(), rawTx)

	require.ErrorIs(t, err, assert.AnError)
	assert.Empty(t, dispatcher.dispatched)
}

func TestSolanaTransactionProcessorPermanentTrigger_Process_RawTransaction_AddressesFilter_MatchesWhenAllAccountsPresent(t *testing.T) {
	nodeID := uuid.New()
	rawTx := mustSolanaRawTransactionEvent(t, nodeID, "sig-123", []string{"acc-1", "acc-2"}, nil)

	f := mustTransactionFilter(t, nodeID, filter.IdentifierTypeAddresses, "acc-1", "acc-2")
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f}}
	dispatcher := &fakeDispatcher{}

	trg := NewSolanaTransactionProcessorPermanentTrigger(filterManager, dispatcher, &fakeProgramErrorRegistryConfigurationManager{}, nil)

	err := trg.Process(context.Background(), rawTx)

	require.NoError(t, err)
	assert.Len(t, dispatcher.dispatched, 1)
}

func TestSolanaTransactionProcessorPermanentTrigger_Process_RawTransaction_AddressesFilter_NoMatchWhenOneAccountMissing(t *testing.T) {
	nodeID := uuid.New()
	rawTx := mustSolanaRawTransactionEvent(t, nodeID, "sig-123", []string{"acc-1"}, nil)

	f := mustTransactionFilter(t, nodeID, filter.IdentifierTypeAddresses, "acc-1", "acc-2")
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f}}
	dispatcher := &fakeDispatcher{}

	trg := NewSolanaTransactionProcessorPermanentTrigger(filterManager, dispatcher, &fakeProgramErrorRegistryConfigurationManager{}, nil)

	err := trg.Process(context.Background(), rawTx)

	require.NoError(t, err)
	assert.Empty(t, dispatcher.dispatched)
}

func TestSolanaTransactionProcessorPermanentTrigger_Process_RawTransaction_FailedTransaction_DecoratesWithDecodedReason(t *testing.T) {
	nodeID := uuid.New()
	errPayload := `"AccountInUse"`
	rawTx := mustSolanaRawTransactionEvent(t, nodeID, "sig-123", nil, &errPayload)

	f := mustTransactionFilter(t, nodeID, filter.IdentifierTypeHash, "sig-123")
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f}}
	dispatcher := &fakeDispatcher{}

	trg := NewSolanaTransactionProcessorPermanentTrigger(filterManager, dispatcher, &fakeProgramErrorRegistryConfigurationManager{}, nil)

	err := trg.Process(context.Background(), rawTx)

	require.NoError(t, err)
	require.Len(t, dispatcher.dispatched, 1)
	dispatched, ok := dispatcher.dispatched[0].(event.SolanaTransactionEvent)
	require.True(t, ok, "a raw transaction is dispatched as a SolanaTransactionEvent, got %T", dispatcher.dispatched[0])
	require.NotNil(t, dispatched.DecodedReason())
	assert.Equal(t, "AccountInUse", *dispatched.DecodedReason())
}

func TestSolanaTransactionProcessorPermanentTrigger_Process_RawTransaction_RegistryLoadError_ReturnsErrorWithoutDispatching(t *testing.T) {
	nodeID := uuid.New()
	errPayload := `{"InstructionError":[0,{"Custom":6002}]}`
	rawTx := mustSolanaRawTransactionEvent(t, nodeID, "sig-123", nil, &errPayload)

	f := mustTransactionFilter(t, nodeID, filter.IdentifierTypeHash, "sig-123")
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f}}
	dispatcher := &fakeDispatcher{}
	registryManager := &fakeProgramErrorRegistryConfigurationManager{err: assert.AnError}

	trg := NewSolanaTransactionProcessorPermanentTrigger(filterManager, dispatcher, registryManager, nil)

	err := trg.Process(context.Background(), rawTx)

	require.ErrorIs(t, err, assert.AnError)
	assert.Empty(t, dispatcher.dispatched)
}

// stubSpecification is a minimal filter.Specification, used only to build a
// *filter.EventFilter for the "ignores other filter types" test.
type stubSpecification struct{}

func (stubSpecification) Strategy() filter.Strategy        { return "STUB" }
func (stubSpecification) EventName() string                { return "stub-event" }
func (stubSpecification) SupportsGlobalScope() bool        { return true }
func (stubSpecification) Matches(event.ContractEvent) bool { return false }
func (stubSpecification) Addresses() []string {
	return nil
}
