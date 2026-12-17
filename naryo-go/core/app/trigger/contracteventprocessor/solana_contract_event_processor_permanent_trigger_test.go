//go:build test

package contracteventprocessor

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/logging"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/trigger"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/decoder"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter/solana"
)

// --- stubs ---

type stubEvent struct{}

func (stubEvent) EventID() uuid.UUID    { return uuid.New() }
func (stubEvent) EventType() event.Type { return event.TypeSlot }
func (stubEvent) NodeID() uuid.UUID     { return uuid.Nil }

// stubFilter is a minimal filter.Filter that is deliberately not a
// *filter.EventFilter, used to verify non-EVENT/non-EventFilter entries are
// ignored.
type stubFilter struct {
	nodeID uuid.UUID
}

func (f stubFilter) ID() uuid.UUID           { return uuid.New() }
func (f stubFilter) Name() filter.Name       { return "stub" }
func (f stubFilter) NodeID() uuid.UUID       { return f.nodeID }
func (f stubFilter) Type() filter.FilterType { return filter.FilterTypeTransaction }
func (s stubFilter) Addresses() []string     { return nil }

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

// decodeCall records a single Decoder.Decode invocation.
type decodeCall struct {
	spec filter.Specification
	raw  decoder.RawPayload
}

// fakeDecoder is a hand-written test double for decoder.Decoder. A nil
// parameters slice (the zero value) reports "no match", matching the real
// Decoder contract.
type fakeDecoder struct {
	calls      []decodeCall
	parameters []parameter.ContractEventParameter
	err        error
}

func (d *fakeDecoder) Decode(spec filter.Specification, raw decoder.RawPayload) ([]parameter.ContractEventParameter, error) {
	d.calls = append(d.calls, decodeCall{spec: spec, raw: raw})
	if d.err != nil {
		return nil, d.err
	}
	return d.parameters, nil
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

// recordingLogger counts Error and Warn calls.
type recordingLogger struct {
	errors   int
	warnings int
}

func (l *recordingLogger) Debug(string, ...any)                         {}
func (l *recordingLogger) Info(string, ...any)                          {}
func (l *recordingLogger) Warn(string, ...any)                          {}
func (l *recordingLogger) Error(string, ...any)                         {}
func (l *recordingLogger) DebugWithCtx(context.Context, string, ...any) {}
func (l *recordingLogger) InfoWithCtx(context.Context, string, ...any)  {}
func (l *recordingLogger) WarnWithCtx(context.Context, string, ...any) {
	l.warnings++
}
func (l *recordingLogger) ErrorWithCtx(context.Context, string, ...any) {
	l.errors++
}

// --- helpers ---

func mustFilterName(t *testing.T, value string) filter.Name {
	t.Helper()
	name, err := filter.NewName(value)
	require.NoError(t, err)
	return name
}

func mustAnchorSpecification(t *testing.T, accountAddress string) solana.AnchorSpecification {
	t.Helper()
	spec, err := solana.NewAnchorSpecification(solana.AnchorSourceInstruction, &accountAddress, nil, "EventName", nil)
	require.NoError(t, err)
	return spec
}

func mustAnchorSpecificationAnyAccount(t *testing.T) solana.AnchorSpecification {
	t.Helper()
	spec, err := solana.NewAnchorSpecification(solana.AnchorSourceInstruction, nil, nil, "EventName", nil)
	require.NoError(t, err)
	return spec
}

func mustSplNativeSpecification(t *testing.T, mintAddress string) solana.SplNativeSpecification {
	t.Helper()
	spec, err := solana.NewSplNativeSpecification(solana.SplInstructionTransfer, &mintAddress)
	require.NoError(t, err)
	return spec
}

func mustEventFilter(t *testing.T, nodeID uuid.UUID, scope filter.Scope, contractAddress *string, spec filter.Specification) *filter.EventFilter {
	t.Helper()
	ef, err := filter.NewEventFilter(
		uuid.New(),
		mustFilterName(t, "test-filter"),
		nodeID,
		scope,
		contractAddress,
		spec,
		nil,
		nil,
	)
	require.NoError(t, err)
	return ef
}

func mustSolanaTransaction(t *testing.T, nodeID uuid.UUID, signature string, instructions []event.InstructionData) event.SolanaTransaction {
	t.Helper()
	tx, err := event.NewSolanaTransaction(nodeID, signature, 42, instructions, nil, nil, nil)
	require.NoError(t, err)
	return tx
}

func mustSolanaBlockEvent(t *testing.T, nodeID uuid.UUID, transactions []event.SolanaTransaction) event.SolanaBlockEvent {
	t.Helper()
	b, err := event.NewSolanaBlockEvent(nodeID, 42, "hash", nil, transactions)
	require.NoError(t, err)
	return b
}

func mustSolanaRawTransactionEvent(t *testing.T, nodeID uuid.UUID, signature string, instructions []event.InstructionData, errPayload *string) event.SolanaRawTransactionEvent {
	t.Helper()
	tx, err := event.NewSolanaRawTransactionEvent(nodeID, signature, 42, instructions, nil, nil, errPayload)
	require.NoError(t, err)
	return tx
}

func contractAddress(value string) *string { return &value }

// --- tests ---

func TestSolanaBlockProcessorPermanentTrigger_Process_MatchesDecodesAndDispatches(t *testing.T) {
	nodeID := uuid.New()
	tx := mustSolanaTransaction(t, nodeID, "sig", []event.InstructionData{
		{ProgramID: "prog-a", Data: []byte{1, 2, 3}, Accounts: []string{"acc-1"}},
	})
	blockEvent := mustSolanaBlockEvent(t, nodeID, []event.SolanaTransaction{tx})

	f := mustEventFilter(t, nodeID, filter.ScopeContract, contractAddress("prog-a"), mustAnchorSpecification(t, "acc-1"))
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f}}
	dec := &fakeDecoder{parameters: []parameter.ContractEventParameter{}}
	dispatcher := &fakeDispatcher{}
	helper := NewContractEventDispatcherHelper(dispatcher)
	logger := &recordingLogger{}
	logging.SetDefaultLogger(logger)

	trg := NewSolanaContractEventProcessorPermanentTrigger(filterManager, dec, helper, common.CommitmentConfirmed, nil)

	err := trg.Process(context.Background(), blockEvent)

	require.NoError(t, err)
	require.Len(t, dec.calls, 1)
	assert.Equal(t, decoder.RawPayload{ProgramID: "prog-a", Data: []byte{1, 2, 3}, Accounts: []string{"acc-1"}}, dec.calls[0].raw)

	require.Len(t, dispatcher.dispatched, 1)
	contractEvent, ok := dispatcher.dispatched[0].(event.SolanaContractEvent)
	require.True(t, ok)
	assert.Equal(t, f.ID(), contractEvent.FilterID())
	assert.Equal(t, nodeID, contractEvent.NodeID())
	assert.Equal(t, "prog-a", contractEvent.ProgramID())
	assert.Equal(t, "sig", contractEvent.Signature())
	assert.Equal(t, uint64(42), contractEvent.Slot())
	assert.Equal(t, "EventName", contractEvent.EventName())
	assert.Equal(t, common.CommitmentConfirmed, contractEvent.Commitment())
	assert.Equal(t, 0, logger.errors)
}

func TestSolanaBlockProcessorPermanentTrigger_Process_FailedTransaction_DoesNotDecodeOrDispatch(t *testing.T) {
	nodeID := uuid.New()
	errMsg := "custom program error: 0x1"
	tx, err := event.NewSolanaTransaction(nodeID, "sig", 42, []event.InstructionData{
		{ProgramID: "prog-a", Data: []byte{1, 2, 3}, Accounts: []string{"acc-1"}},
	}, nil, nil, &errMsg)
	require.NoError(t, err)
	blockEvent := mustSolanaBlockEvent(t, nodeID, []event.SolanaTransaction{tx})

	f := mustEventFilter(t, nodeID, filter.ScopeContract, contractAddress("prog-a"), mustAnchorSpecification(t, "acc-1"))
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f}}
	dec := &fakeDecoder{parameters: []parameter.ContractEventParameter{}}
	dispatcher := &fakeDispatcher{}

	trg := NewSolanaContractEventProcessorPermanentTrigger(filterManager, dec, NewContractEventDispatcherHelper(dispatcher), common.CommitmentConfirmed, nil)

	require.NoError(t, trg.Process(context.Background(), blockEvent))

	assert.Empty(t, dec.calls)
	assert.Empty(t, dispatcher.dispatched)
}

func TestSolanaBlockProcessorPermanentTrigger_Process_StampsConfiguredCommitment(t *testing.T) {
	for _, commitment := range common.AllCommitments() {
		t.Run(commitment.String(), func(t *testing.T) {
			nodeID := uuid.New()
			tx := mustSolanaTransaction(t, nodeID, "sig", []event.InstructionData{
				{ProgramID: "prog-a", Data: []byte{1, 2, 3}, Accounts: []string{"acc-1"}},
			})
			blockEvent := mustSolanaBlockEvent(t, nodeID, []event.SolanaTransaction{tx})

			f := mustEventFilter(t, nodeID, filter.ScopeContract, contractAddress("prog-a"), mustAnchorSpecification(t, "acc-1"))
			filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f}}
			dec := &fakeDecoder{parameters: []parameter.ContractEventParameter{}}
			dispatcher := &fakeDispatcher{}

			trg := NewSolanaContractEventProcessorPermanentTrigger(filterManager, dec, NewContractEventDispatcherHelper(dispatcher), commitment, nil)

			require.NoError(t, trg.Process(context.Background(), blockEvent))

			require.Len(t, dispatcher.dispatched, 1)
			contractEvent, ok := dispatcher.dispatched[0].(event.SolanaContractEvent)
			require.True(t, ok)
			assert.Equal(t, commitment, contractEvent.Commitment())
		})
	}
}

func TestSolanaBlockProcessorPermanentTrigger_Process_ContractScopeFilter_OnlyMatchesItsOwnProgram(t *testing.T) {
	nodeID := uuid.New()
	tx := mustSolanaTransaction(t, nodeID, "sig", []event.InstructionData{
		{ProgramID: "prog-a", Accounts: []string{"acc-1"}},
		{ProgramID: "prog-b", Accounts: []string{"acc-1"}},
	})
	blockEvent := mustSolanaBlockEvent(t, nodeID, []event.SolanaTransaction{tx})

	f := mustEventFilter(t, nodeID, filter.ScopeContract, contractAddress("prog-a"), mustAnchorSpecification(t, "acc-1"))
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f}}
	dec := &fakeDecoder{parameters: []parameter.ContractEventParameter{}}
	dispatcher := &fakeDispatcher{}
	helper := NewContractEventDispatcherHelper(dispatcher)

	trg := NewSolanaContractEventProcessorPermanentTrigger(filterManager, dec, helper, common.CommitmentConfirmed, nil)

	err := trg.Process(context.Background(), blockEvent)

	require.NoError(t, err)
	require.Len(t, dec.calls, 1, "decoder must only run for the matching program")
	require.Len(t, dispatcher.dispatched, 1)
	contractEvent := dispatcher.dispatched[0].(event.SolanaContractEvent)
	assert.Equal(t, "prog-a", contractEvent.ProgramID())
}

func TestSolanaBlockProcessorPermanentTrigger_Process_AnchorAccountAddressMismatch_DoesNotDecode(t *testing.T) {
	nodeID := uuid.New()
	tx := mustSolanaTransaction(t, nodeID, "sig", []event.InstructionData{
		{ProgramID: "prog-a", Accounts: []string{"acc-other"}},
	})
	blockEvent := mustSolanaBlockEvent(t, nodeID, []event.SolanaTransaction{tx})

	f := mustEventFilter(t, nodeID, filter.ScopeContract, contractAddress("prog-a"), mustAnchorSpecification(t, "acc-1"))
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f}}
	dec := &fakeDecoder{parameters: []parameter.ContractEventParameter{}}
	dispatcher := &fakeDispatcher{}

	trg := NewSolanaContractEventProcessorPermanentTrigger(filterManager, dec, NewContractEventDispatcherHelper(dispatcher), common.CommitmentConfirmed, nil)

	err := trg.Process(context.Background(), blockEvent)

	require.NoError(t, err)
	assert.Empty(t, dec.calls, "the instruction's accounts don't include the specification's AccountAddress")
	assert.Empty(t, dispatcher.dispatched)
}

func TestSolanaBlockProcessorPermanentTrigger_Process_AnchorNilAccountAddress_MatchesAnyAccount(t *testing.T) {
	nodeID := uuid.New()
	tx := mustSolanaTransaction(t, nodeID, "sig", []event.InstructionData{
		{ProgramID: "prog-a", Accounts: []string{"acc-other"}},
	})
	blockEvent := mustSolanaBlockEvent(t, nodeID, []event.SolanaTransaction{tx})

	f := mustEventFilter(t, nodeID, filter.ScopeContract, contractAddress("prog-a"), mustAnchorSpecificationAnyAccount(t))
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f}}
	dec := &fakeDecoder{parameters: []parameter.ContractEventParameter{}}
	dispatcher := &fakeDispatcher{}

	trg := NewSolanaContractEventProcessorPermanentTrigger(filterManager, dec, NewContractEventDispatcherHelper(dispatcher), common.CommitmentConfirmed, nil)

	err := trg.Process(context.Background(), blockEvent)

	require.NoError(t, err)
	assert.Len(t, dec.calls, 1, "a nil AccountAddress must match regardless of which accounts the instruction touches")
}

func mustAnchorSpecificationAddressParameter(t *testing.T, accountAddress *string, position int) solana.AnchorSpecification {
	t.Helper()
	definition, err := solana.NewPublicKeyParameterDefinition(position)
	require.NoError(t, err)
	spec, err := solana.NewAnchorSpecification(
		solana.AnchorSourceEmitCPI, accountAddress, &position, "Issued", []filter.ParameterDefinition{definition},
	)
	require.NoError(t, err)
	return spec
}

func TestSolanaBlockProcessorPermanentTrigger_Process_AnchorAddressParameter(t *testing.T) {
	mint := "mint-1"
	publicKey := func(value string) []parameter.ContractEventParameter {
		p, err := parameter.NewSolanaPublicKeyParameter(0, value)
		require.NoError(t, err)
		return []parameter.ContractEventParameter{p}
	}
	boolean, err := parameter.NewBoolParameter(0, true)
	require.NoError(t, err)

	tests := []struct {
		name             string
		accountAddress   *string
		accounts         []string
		decoded          []parameter.ContractEventParameter
		expectDispatches int
	}{
		{
			// The EMIT_CPI inner instruction holds only the event authority:
			// the mint is matched against the decoded event, not the accounts.
			name:             "ParameterEqualsAddress_AccountsWithoutMint_Dispatches",
			accountAddress:   &mint,
			accounts:         []string{"event-authority"},
			decoded:          publicKey(mint),
			expectDispatches: 1,
		},
		{
			name:             "ParameterDiffersFromAddress_Discards",
			accountAddress:   &mint,
			accounts:         []string{"event-authority"},
			decoded:          publicKey("mint-2"),
			expectDispatches: 0,
		},
		{
			// The address parameter replaces the accounts check, it is not
			// added to it: the mint being among the accounts is not enough.
			name:             "ParameterDiffersFromAddress_AccountsWithMint_Discards",
			accountAddress:   &mint,
			accounts:         []string{"event-authority", mint},
			decoded:          publicKey("mint-2"),
			expectDispatches: 0,
		},
		{
			name:             "ParameterIsNotAnAddress_Discards",
			accountAddress:   &mint,
			accounts:         []string{"event-authority"},
			decoded:          []parameter.ContractEventParameter{boolean},
			expectDispatches: 0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			nodeID := uuid.New()
			tx := mustSolanaTransaction(t, nodeID, "sig", []event.InstructionData{
				{ProgramID: "prog-a", Accounts: tt.accounts, Inner: true},
			})
			blockEvent := mustSolanaBlockEvent(t, nodeID, []event.SolanaTransaction{tx})
			f := mustEventFilter(t, nodeID, filter.ScopeContract, contractAddress("prog-a"), mustAnchorSpecificationAddressParameter(t, tt.accountAddress, 0))
			dec := &fakeDecoder{parameters: tt.decoded}
			dispatcher := &fakeDispatcher{}
			trg := NewSolanaContractEventProcessorPermanentTrigger(
				&fakeFilterConfigurationManager{filters: []filter.Filter{f}},
				dec, NewContractEventDispatcherHelper(dispatcher), common.CommitmentConfirmed,
				nil,
			)

			err := trg.Process(context.Background(), blockEvent)

			require.NoError(t, err)
			assert.Len(t, dec.calls, 1, "the instruction must be decoded to read the address parameter")
			assert.Len(t, dispatcher.dispatched, tt.expectDispatches)
		})
	}
}

func TestSolanaBlockProcessorPermanentTrigger_Process_SplNativeMintAddressMatch_Decodes(t *testing.T) {
	nodeID := uuid.New()
	tx := mustSolanaTransaction(t, nodeID, "sig", []event.InstructionData{
		{ProgramID: "prog-a", Accounts: []string{"mint-1"}},
	})
	blockEvent := mustSolanaBlockEvent(t, nodeID, []event.SolanaTransaction{tx})

	f := mustEventFilter(t, nodeID, filter.ScopeContract, contractAddress("prog-a"), mustSplNativeSpecification(t, "mint-1"))
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f}}
	dec := &fakeDecoder{parameters: []parameter.ContractEventParameter{}}

	trg := NewSolanaContractEventProcessorPermanentTrigger(filterManager, dec, NewContractEventDispatcherHelper(&fakeDispatcher{}), common.CommitmentConfirmed, nil)

	err := trg.Process(context.Background(), blockEvent)

	require.NoError(t, err)
	assert.Len(t, dec.calls, 1)
}

func TestSolanaBlockProcessorPermanentTrigger_Process_SplNativeMintAddressMismatch_DoesNotDecode(t *testing.T) {
	nodeID := uuid.New()
	tx := mustSolanaTransaction(t, nodeID, "sig", []event.InstructionData{
		{ProgramID: "prog-a", Accounts: []string{"mint-other"}},
	})
	blockEvent := mustSolanaBlockEvent(t, nodeID, []event.SolanaTransaction{tx})

	f := mustEventFilter(t, nodeID, filter.ScopeContract, contractAddress("prog-a"), mustSplNativeSpecification(t, "mint-1"))
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f}}
	dec := &fakeDecoder{parameters: []parameter.ContractEventParameter{}}

	trg := NewSolanaContractEventProcessorPermanentTrigger(filterManager, dec, NewContractEventDispatcherHelper(&fakeDispatcher{}), common.CommitmentConfirmed, nil)

	err := trg.Process(context.Background(), blockEvent)

	require.NoError(t, err)
	assert.Empty(t, dec.calls, "the instruction's accounts don't include the specification's MintAddress")
}

func TestSolanaBlockProcessorPermanentTrigger_Process_NoMatch_DoesNotDispatch(t *testing.T) {
	nodeID := uuid.New()
	tx := mustSolanaTransaction(t, nodeID, "sig", []event.InstructionData{{ProgramID: "prog-a", Accounts: []string{"acc-1"}}})
	blockEvent := mustSolanaBlockEvent(t, nodeID, []event.SolanaTransaction{tx})

	f := mustEventFilter(t, nodeID, filter.ScopeContract, contractAddress("prog-a"), mustAnchorSpecification(t, "acc-1"))
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f}}
	dec := &fakeDecoder{parameters: nil} // nil == no match
	dispatcher := &fakeDispatcher{}
	helper := NewContractEventDispatcherHelper(dispatcher)

	trg := NewSolanaContractEventProcessorPermanentTrigger(filterManager, dec, helper, common.CommitmentConfirmed, nil)

	err := trg.Process(context.Background(), blockEvent)

	require.NoError(t, err)
	assert.Empty(t, dispatcher.dispatched)
}

func TestSolanaBlockProcessorPermanentTrigger_Process_DecodeError_ReturnsError(t *testing.T) {
	nodeID := uuid.New()
	tx := mustSolanaTransaction(t, nodeID, "sig", []event.InstructionData{
		{ProgramID: "prog-a", Accounts: []string{"acc-1"}},
		{ProgramID: "prog-a", Accounts: []string{"acc-1"}},
	})
	blockEvent := mustSolanaBlockEvent(t, nodeID, []event.SolanaTransaction{tx})

	f := mustEventFilter(t, nodeID, filter.ScopeContract, contractAddress("prog-a"), mustAnchorSpecification(t, "acc-1"))
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f}}
	decodeErr := errors.New("decode failed")
	dec := &fakeDecoder{err: decodeErr}
	dispatcher := &fakeDispatcher{}
	helper := NewContractEventDispatcherHelper(dispatcher)
	logger := &recordingLogger{}
	logging.SetDefaultLogger(logger)

	trg := NewSolanaContractEventProcessorPermanentTrigger(filterManager, dec, helper, common.CommitmentConfirmed, nil)

	err := trg.Process(context.Background(), blockEvent)

	require.ErrorIs(t, err, decodeErr)
	assert.Empty(t, dispatcher.dispatched)
	assert.Len(t, dec.calls, 1, "processing stops at the first decode failure")
	assert.Equal(t, 0, logger.errors, "the error is returned, not logged")
}

func TestSolanaBlockProcessorPermanentTrigger_Process_SkipsEmptyBlock(t *testing.T) {
	nodeID := uuid.New()
	blockEvent := mustSolanaBlockEvent(t, nodeID, nil)

	filterManager := &fakeFilterConfigurationManager{}
	trg := NewSolanaContractEventProcessorPermanentTrigger(filterManager, &fakeDecoder{}, NewContractEventDispatcherHelper(&fakeDispatcher{}), common.CommitmentConfirmed, nil)

	err := trg.Process(context.Background(), blockEvent)

	require.NoError(t, err)
	assert.False(t, filterManager.loadCalled, "filters must not be loaded for an empty block")
}

func TestSolanaBlockProcessorPermanentTrigger_Process_NoActiveFilters_DoesNotCallDecoder(t *testing.T) {
	nodeID := uuid.New()
	tx := mustSolanaTransaction(t, nodeID, "sig", []event.InstructionData{{ProgramID: "prog-a", Accounts: []string{"acc-1"}}})
	blockEvent := mustSolanaBlockEvent(t, nodeID, []event.SolanaTransaction{tx})

	filterManager := &fakeFilterConfigurationManager{}
	dec := &fakeDecoder{}
	trg := NewSolanaContractEventProcessorPermanentTrigger(filterManager, dec, NewContractEventDispatcherHelper(&fakeDispatcher{}), common.CommitmentConfirmed, nil)

	err := trg.Process(context.Background(), blockEvent)

	require.NoError(t, err)
	assert.Empty(t, dec.calls)
}

func TestSolanaBlockProcessorPermanentTrigger_Process_IgnoresFiltersFromOtherNodesAndOtherTypes(t *testing.T) {
	nodeID := uuid.New()
	otherNodeID := uuid.New()
	tx := mustSolanaTransaction(t, nodeID, "sig", []event.InstructionData{{ProgramID: "prog-a", Accounts: []string{"acc-1"}}})
	blockEvent := mustSolanaBlockEvent(t, nodeID, []event.SolanaTransaction{tx})

	otherNodeFilter := mustEventFilter(t, otherNodeID, filter.ScopeContract, contractAddress("prog-a"), mustAnchorSpecification(t, "acc-1"))
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{otherNodeFilter, stubFilter{nodeID: nodeID}}}
	dec := &fakeDecoder{parameters: []parameter.ContractEventParameter{}}

	trg := NewSolanaContractEventProcessorPermanentTrigger(filterManager, dec, NewContractEventDispatcherHelper(&fakeDispatcher{}), common.CommitmentConfirmed, nil)

	err := trg.Process(context.Background(), blockEvent)

	require.NoError(t, err)
	assert.Empty(t, dec.calls)
}

func TestSolanaBlockProcessorPermanentTrigger_Process_IgnoresUnsupportedEvent(t *testing.T) {
	filterManager := &fakeFilterConfigurationManager{}
	trg := NewSolanaContractEventProcessorPermanentTrigger(filterManager, &fakeDecoder{}, NewContractEventDispatcherHelper(&fakeDispatcher{}), common.CommitmentConfirmed, nil)

	err := trg.Process(context.Background(), stubEvent{})

	require.NoError(t, err)
	assert.False(t, filterManager.loadCalled)
}

func TestSolanaBlockProcessorPermanentTrigger_Supports(t *testing.T) {
	trg := NewSolanaContractEventProcessorPermanentTrigger(&fakeFilterConfigurationManager{}, &fakeDecoder{}, NewContractEventDispatcherHelper(&fakeDispatcher{}), common.CommitmentConfirmed, nil)

	assert.True(t, trg.Supports(mustSolanaBlockEvent(t, uuid.New(), nil)))
	assert.True(t, trg.Supports(mustSolanaRawTransactionEvent(t, uuid.New(), "sig", nil, nil)))
	assert.False(t, trg.Supports(stubEvent{}))
}

// --- raw transaction events ---

func TestSolanaBlockProcessorPermanentTrigger_Process_RawTransaction_MatchesDecodesAndDispatches(t *testing.T) {
	nodeID := uuid.New()
	rawTx := mustSolanaRawTransactionEvent(t, nodeID, "sig", []event.InstructionData{
		{ProgramID: "prog-a", Data: []byte{1, 2, 3}, Accounts: []string{"acc-1"}},
	}, nil)

	f := mustEventFilter(t, nodeID, filter.ScopeContract, contractAddress("prog-a"), mustAnchorSpecification(t, "acc-1"))
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f}}
	dec := &fakeDecoder{parameters: []parameter.ContractEventParameter{}}
	dispatcher := &fakeDispatcher{}
	logger := &recordingLogger{}
	logging.SetDefaultLogger(logger)

	trg := NewSolanaContractEventProcessorPermanentTrigger(filterManager, dec, NewContractEventDispatcherHelper(dispatcher), common.CommitmentConfirmed, nil)

	err := trg.Process(context.Background(), rawTx)

	require.NoError(t, err)
	require.Len(t, dec.calls, 1)
	assert.Equal(t, decoder.RawPayload{ProgramID: "prog-a", Data: []byte{1, 2, 3}, Accounts: []string{"acc-1"}}, dec.calls[0].raw)

	require.Len(t, dispatcher.dispatched, 1)
	contractEvent, ok := dispatcher.dispatched[0].(event.SolanaContractEvent)
	require.True(t, ok)
	assert.Equal(t, f.ID(), contractEvent.FilterID())
	assert.Equal(t, nodeID, contractEvent.NodeID())
	assert.Equal(t, "prog-a", contractEvent.ProgramID())
	assert.Equal(t, "sig", contractEvent.Signature())
	assert.Equal(t, uint64(42), contractEvent.Slot())
	assert.Equal(t, "EventName", contractEvent.EventName())
	assert.Equal(t, common.CommitmentConfirmed, contractEvent.Commitment())
	assert.Equal(t, 0, logger.errors)
}

func TestSolanaBlockProcessorPermanentTrigger_Process_RawTransaction_EveryMatchingInstructionIsDispatched(t *testing.T) {
	nodeID := uuid.New()
	rawTx := mustSolanaRawTransactionEvent(t, nodeID, "sig", []event.InstructionData{
		{ProgramID: "prog-a", Data: []byte{1}, Accounts: []string{"acc-1"}},
		{ProgramID: "prog-a", Data: []byte{2}, Accounts: []string{"acc-1"}, Inner: true},
	}, nil)

	f := mustEventFilter(t, nodeID, filter.ScopeContract, contractAddress("prog-a"), mustAnchorSpecification(t, "acc-1"))
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f}}
	dec := &fakeDecoder{parameters: []parameter.ContractEventParameter{}}
	dispatcher := &fakeDispatcher{}

	trg := NewSolanaContractEventProcessorPermanentTrigger(filterManager, dec, NewContractEventDispatcherHelper(dispatcher), common.CommitmentConfirmed, nil)

	require.NoError(t, trg.Process(context.Background(), rawTx))

	require.Len(t, dispatcher.dispatched, 2)
	require.Len(t, dec.calls, 2)
	assert.Equal(t, []byte{1}, dec.calls[0].raw.Data)
	assert.Equal(t, []byte{2}, dec.calls[1].raw.Data)
}

func TestSolanaBlockProcessorPermanentTrigger_Process_RawTransaction_FailedTransaction_DoesNotDecodeOrDispatch(t *testing.T) {
	nodeID := uuid.New()
	errMsg := `{"InstructionError":[0,{"Custom":1}]}`
	rawTx := mustSolanaRawTransactionEvent(t, nodeID, "sig", []event.InstructionData{
		{ProgramID: "prog-a", Data: []byte{1, 2, 3}, Accounts: []string{"acc-1"}},
	}, &errMsg)

	f := mustEventFilter(t, nodeID, filter.ScopeContract, contractAddress("prog-a"), mustAnchorSpecification(t, "acc-1"))
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f}}
	dec := &fakeDecoder{parameters: []parameter.ContractEventParameter{}}
	dispatcher := &fakeDispatcher{}

	trg := NewSolanaContractEventProcessorPermanentTrigger(filterManager, dec, NewContractEventDispatcherHelper(dispatcher), common.CommitmentConfirmed, nil)

	require.NoError(t, trg.Process(context.Background(), rawTx))

	assert.Empty(t, dec.calls)
	assert.Empty(t, dispatcher.dispatched)
}

func TestSolanaBlockProcessorPermanentTrigger_Process_RawTransaction_ContractScopeFilter_OnlyMatchesItsOwnProgram(t *testing.T) {
	nodeID := uuid.New()
	rawTx := mustSolanaRawTransactionEvent(t, nodeID, "sig", []event.InstructionData{
		{ProgramID: "prog-a", Accounts: []string{"acc-1"}},
		{ProgramID: "prog-b", Accounts: []string{"acc-1"}},
	}, nil)

	f := mustEventFilter(t, nodeID, filter.ScopeContract, contractAddress("prog-a"), mustAnchorSpecification(t, "acc-1"))
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f}}
	dec := &fakeDecoder{parameters: []parameter.ContractEventParameter{}}
	dispatcher := &fakeDispatcher{}

	trg := NewSolanaContractEventProcessorPermanentTrigger(filterManager, dec, NewContractEventDispatcherHelper(dispatcher), common.CommitmentConfirmed, nil)

	require.NoError(t, trg.Process(context.Background(), rawTx))

	require.Len(t, dec.calls, 1, "decoder must only run for the matching program")
	require.Len(t, dispatcher.dispatched, 1)
	assert.Equal(t, "prog-a", dispatcher.dispatched[0].(event.SolanaContractEvent).ProgramID())
}

func TestSolanaBlockProcessorPermanentTrigger_Process_RawTransaction_AccountAddressMismatch_DoesNotDecode(t *testing.T) {
	nodeID := uuid.New()
	rawTx := mustSolanaRawTransactionEvent(t, nodeID, "sig", []event.InstructionData{
		{ProgramID: "prog-a", Accounts: []string{"acc-other"}},
	}, nil)

	f := mustEventFilter(t, nodeID, filter.ScopeContract, contractAddress("prog-a"), mustAnchorSpecification(t, "acc-1"))
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f}}
	dec := &fakeDecoder{parameters: []parameter.ContractEventParameter{}}
	dispatcher := &fakeDispatcher{}

	trg := NewSolanaContractEventProcessorPermanentTrigger(filterManager, dec, NewContractEventDispatcherHelper(dispatcher), common.CommitmentConfirmed, nil)

	require.NoError(t, trg.Process(context.Background(), rawTx))

	assert.Empty(t, dec.calls)
	assert.Empty(t, dispatcher.dispatched)
}

func TestSolanaBlockProcessorPermanentTrigger_Process_RawTransaction_NoMatch_DoesNotDispatch(t *testing.T) {
	nodeID := uuid.New()
	rawTx := mustSolanaRawTransactionEvent(t, nodeID, "sig", []event.InstructionData{{ProgramID: "prog-a", Accounts: []string{"acc-1"}}}, nil)

	f := mustEventFilter(t, nodeID, filter.ScopeContract, contractAddress("prog-a"), mustAnchorSpecification(t, "acc-1"))
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f}}
	dec := &fakeDecoder{parameters: nil} // nil == no match
	dispatcher := &fakeDispatcher{}

	trg := NewSolanaContractEventProcessorPermanentTrigger(filterManager, dec, NewContractEventDispatcherHelper(dispatcher), common.CommitmentConfirmed, nil)

	require.NoError(t, trg.Process(context.Background(), rawTx))

	assert.Len(t, dec.calls, 1)
	assert.Empty(t, dispatcher.dispatched)
}

func TestSolanaBlockProcessorPermanentTrigger_Process_RawTransaction_DecodeError_ReturnsError(t *testing.T) {
	nodeID := uuid.New()
	rawTx := mustSolanaRawTransactionEvent(t, nodeID, "sig", []event.InstructionData{
		{ProgramID: "prog-a", Accounts: []string{"acc-1"}},
		{ProgramID: "prog-a", Accounts: []string{"acc-1"}},
	}, nil)

	f := mustEventFilter(t, nodeID, filter.ScopeContract, contractAddress("prog-a"), mustAnchorSpecification(t, "acc-1"))
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f}}
	decodeErr := errors.New("decode failed")
	dec := &fakeDecoder{err: decodeErr}
	dispatcher := &fakeDispatcher{}
	logger := &recordingLogger{}
	logging.SetDefaultLogger(logger)

	trg := NewSolanaContractEventProcessorPermanentTrigger(filterManager, dec, NewContractEventDispatcherHelper(dispatcher), common.CommitmentConfirmed, nil)

	require.ErrorIs(t, trg.Process(context.Background(), rawTx), decodeErr)

	assert.Empty(t, dispatcher.dispatched)
	assert.Len(t, dec.calls, 1, "processing stops at the first decode failure")
	assert.Equal(t, 0, logger.errors, "the error is returned, not logged")
}

func TestSolanaBlockProcessorPermanentTrigger_Process_RawTransaction_NoActiveFilters_DoesNotCallDecoder(t *testing.T) {
	nodeID := uuid.New()
	rawTx := mustSolanaRawTransactionEvent(t, nodeID, "sig", []event.InstructionData{{ProgramID: "prog-a", Accounts: []string{"acc-1"}}}, nil)

	filterManager := &fakeFilterConfigurationManager{}
	dec := &fakeDecoder{}
	trg := NewSolanaContractEventProcessorPermanentTrigger(filterManager, dec, NewContractEventDispatcherHelper(&fakeDispatcher{}), common.CommitmentConfirmed, nil)

	require.NoError(t, trg.Process(context.Background(), rawTx))

	assert.True(t, filterManager.loadCalled)
	assert.Empty(t, dec.calls)
}

func TestSolanaBlockProcessorPermanentTrigger_Process_RawTransaction_IgnoresFiltersFromOtherNodesAndOtherTypes(t *testing.T) {
	nodeID := uuid.New()
	otherNodeID := uuid.New()
	rawTx := mustSolanaRawTransactionEvent(t, nodeID, "sig", []event.InstructionData{{ProgramID: "prog-a", Accounts: []string{"acc-1"}}}, nil)

	otherNodeFilter := mustEventFilter(t, otherNodeID, filter.ScopeContract, contractAddress("prog-a"), mustAnchorSpecification(t, "acc-1"))
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{otherNodeFilter, stubFilter{nodeID: nodeID}}}
	dec := &fakeDecoder{parameters: []parameter.ContractEventParameter{}}

	trg := NewSolanaContractEventProcessorPermanentTrigger(filterManager, dec, NewContractEventDispatcherHelper(&fakeDispatcher{}), common.CommitmentConfirmed, nil)

	require.NoError(t, trg.Process(context.Background(), rawTx))

	assert.Empty(t, dec.calls)
}

func TestSolanaBlockProcessorPermanentTrigger_Process_RawTransaction_FilterLoadError_ReturnsError(t *testing.T) {
	nodeID := uuid.New()
	rawTx := mustSolanaRawTransactionEvent(t, nodeID, "sig", []event.InstructionData{{ProgramID: "prog-a", Accounts: []string{"acc-1"}}}, nil)

	filterManager := &fakeFilterConfigurationManager{err: assert.AnError}
	dec := &fakeDecoder{}
	trg := NewSolanaContractEventProcessorPermanentTrigger(filterManager, dec, NewContractEventDispatcherHelper(&fakeDispatcher{}), common.CommitmentConfirmed, nil)

	err := trg.Process(context.Background(), rawTx)

	require.ErrorIs(t, err, assert.AnError)
	assert.Empty(t, dec.calls)
}

func TestSolanaBlockProcessorPermanentTrigger_Process_UntrustedEvent_LogsWarningAndContinues(t *testing.T) {
	nodeID := uuid.New()
	tx := mustSolanaTransaction(t, nodeID, "sig", []event.InstructionData{
		{ProgramID: "prog-a", Accounts: []string{"acc-1"}},
		{ProgramID: "prog-a", Accounts: []string{"acc-1"}},
	})
	blockEvent := mustSolanaBlockEvent(t, nodeID, []event.SolanaTransaction{tx})

	f := mustEventFilter(t, nodeID, filter.ScopeContract, contractAddress("prog-a"), mustAnchorSpecification(t, "acc-1"))
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f}}
	dec := &fakeDecoder{err: domainerrors.NewUntrustedEventError("prog-a", "not an inner instruction")}
	dispatcher := &fakeDispatcher{}
	helper := NewContractEventDispatcherHelper(dispatcher)
	logger := &recordingLogger{}
	logging.SetDefaultLogger(logger)

	trg := NewSolanaContractEventProcessorPermanentTrigger(filterManager, dec, helper, common.CommitmentConfirmed, nil)

	err := trg.Process(context.Background(), blockEvent)

	require.NoError(t, err)
	assert.Empty(t, dispatcher.dispatched)
	assert.Len(t, dec.calls, 2, "both instructions must still be attempted")
	assert.Equal(t, 2, logger.warnings)
	assert.Equal(t, 0, logger.errors)
}

func TestSolanaBlockProcessorPermanentTrigger_Process_ForwardsInnerFlag(t *testing.T) {
	nodeID := uuid.New()
	tx := mustSolanaTransaction(t, nodeID, "sig", []event.InstructionData{
		{ProgramID: "prog-a", Accounts: []string{"acc-1"}, Inner: true},
	})
	blockEvent := mustSolanaBlockEvent(t, nodeID, []event.SolanaTransaction{tx})

	f := mustEventFilter(t, nodeID, filter.ScopeContract, contractAddress("prog-a"), mustAnchorSpecification(t, "acc-1"))
	filterManager := &fakeFilterConfigurationManager{filters: []filter.Filter{f}}
	dec := &fakeDecoder{}
	helper := NewContractEventDispatcherHelper(&fakeDispatcher{})
	logging.SetDefaultLogger(&recordingLogger{})

	trg := NewSolanaContractEventProcessorPermanentTrigger(filterManager, dec, helper, common.CommitmentConfirmed, nil)

	require.NoError(t, trg.Process(context.Background(), blockEvent))
	require.Len(t, dec.calls, 1)
	assert.True(t, dec.calls[0].raw.Inner)
}
