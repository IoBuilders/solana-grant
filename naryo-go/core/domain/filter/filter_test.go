//go:build test

package filter

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
)

func validSyncState(t *testing.T, filterID uuid.UUID) *SyncState {
	t.Helper()
	state, err := NewSyncState(filterID, 0, SyncStatusIdle)
	require.NoError(t, err)
	return state
}

// stubSpecification is a minimal Specification used to exercise the Filter
// aggregate without pulling in any chain-specific package.
// Its address records what stubTemplate.Build restricted it to, and
// noGlobalScope makes it reject GLOBAL scope.
type stubSpecification struct {
	address       string
	noGlobalScope bool
}

func (stubSpecification) Strategy() Strategy               { return Strategy("STUB") }
func (stubSpecification) EventName() string                { return "stub-event" }
func (stubSpecification) Matches(event.ContractEvent) bool { return false }
func (s stubSpecification) SupportsGlobalScope() bool      { return !s.noGlobalScope }
func (stubSpecification) Addresses() []string {
	return nil
}

func validSpec() Specification {
	return stubSpecification{}
}

func ptr(s string) *string {
	return &s
}

func TestNewEventFilter(t *testing.T) {
	id := uuid.New()
	nodeID := uuid.New()
	name, err := NewName("transfers")
	require.NoError(t, err)

	t.Run("ValidContractScope", func(t *testing.T) {
		f, err := NewEventFilter(id, name, nodeID, ScopeContract, ptr("TokenkegQfeZyiNwAJbNbGKPFXCWuBvf9Ss623VQ5DA"), validSpec(), validSyncState(t, id), nil)
		assert.NoError(t, err)
		assert.NotNil(t, f)
		assert.Equal(t, ScopeContract, f.Scope)
	})

	t.Run("ValidGlobalScope", func(t *testing.T) {
		f, err := NewEventFilter(id, name, nodeID, ScopeGlobal, nil, validSpec(), validSyncState(t, id), nil)
		assert.NoError(t, err)
		assert.NotNil(t, f)
	})

	t.Run("ContractScopeWithoutContractID", func(t *testing.T) {
		_, err := NewEventFilter(id, name, nodeID, ScopeContract, nil, validSpec(), validSyncState(t, id), nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("ContractScopeBlankContractID", func(t *testing.T) {
		_, err := NewEventFilter(id, name, nodeID, ScopeContract, ptr("   "), validSpec(), validSyncState(t, id), nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("GlobalScopeUnsupportedBySpecification", func(t *testing.T) {
		_, err := NewEventFilter(id, name, nodeID, ScopeGlobal, nil, stubSpecification{noGlobalScope: true}, validSyncState(t, id), nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("ContractScopeUnaffectedBySpecificationGlobalSupport", func(t *testing.T) {
		_, err := NewEventFilter(id, name, nodeID, ScopeContract, ptr("SomeProgram"), stubSpecification{noGlobalScope: true}, validSyncState(t, id), nil)
		assert.NoError(t, err)
	})

	t.Run("GlobalScopeWithContractID", func(t *testing.T) {
		_, err := NewEventFilter(id, name, nodeID, ScopeGlobal, ptr("SomeProgram"), validSpec(), validSyncState(t, id), nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("NilID", func(t *testing.T) {
		// SyncState is built as a literal here: its constructor rejects a nil
		// FilterID, but the aggregate's ID check must fire first anyway.
		_, err := NewEventFilter(uuid.Nil, name, nodeID, ScopeGlobal, nil, validSpec(), &SyncState{FilterID: uuid.Nil, Status: SyncStatusIdle}, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("BlankName", func(t *testing.T) {
		_, err := NewEventFilter(id, Name("  "), nodeID, ScopeGlobal, nil, validSpec(), validSyncState(t, id), nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("NilNodeID", func(t *testing.T) {
		_, err := NewEventFilter(id, name, uuid.Nil, ScopeGlobal, nil, validSpec(), validSyncState(t, id), nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("InvalidScope", func(t *testing.T) {
		_, err := NewEventFilter(id, name, nodeID, Scope("PROGRAM"), nil, validSpec(), validSyncState(t, id), nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("NilSpecification", func(t *testing.T) {
		_, err := NewEventFilter(id, name, nodeID, ScopeGlobal, nil, nil, validSyncState(t, id), nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("SyncStateOfAnotherFilter", func(t *testing.T) {
		_, err := NewEventFilter(id, name, nodeID, ScopeGlobal, nil, validSpec(), validSyncState(t, uuid.New()), nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("WithDynamicFilters", func(t *testing.T) {
		dynamic, err := NewDynamicEventFilter(name, ScopeGlobal, nil, nil, stubTemplate{})
		require.NoError(t, err)

		f, err := NewEventFilter(id, name, nodeID, ScopeGlobal, nil, validSpec(), nil, []DynamicFilter{dynamic})
		require.NoError(t, err)
		assert.Equal(t, []DynamicFilter{dynamic}, f.DynamicFilters())

		f.DynamicFilters()[0] = nil
		assert.Equal(t, []DynamicFilter{dynamic}, f.DynamicFilters())
	})

	t.Run("NilDynamicFilter", func(t *testing.T) {
		_, err := NewEventFilter(id, name, nodeID, ScopeGlobal, nil, validSpec(), nil, []DynamicFilter{nil})
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})
}

// matchingSpecification is a Specification stub whose Matches result is
// configured per test.
type matchingSpecification struct {
	matches bool
}

func (matchingSpecification) Strategy() Strategy                 { return Strategy("STUB") }
func (matchingSpecification) EventName() string                  { return "stub-event" }
func (s matchingSpecification) Matches(event.ContractEvent) bool { return s.matches }
func (matchingSpecification) SupportsGlobalScope() bool          { return true }
func (matchingSpecification) Addresses() []string {
	return nil
}

// stubContractEvent is a minimal ContractEvent test double.
type stubContractEvent struct{}

func (stubContractEvent) EventID() uuid.UUID                             { return uuid.New() }
func (stubContractEvent) EventType() event.Type                          { return event.TypeContract }
func (stubContractEvent) NodeID() uuid.UUID                              { return uuid.Nil }
func (stubContractEvent) Parameters() []parameter.ContractEventParameter { return nil }
func (stubContractEvent) EventName() string                              { return "" }
func (stubContractEvent) Commitment() common.Commitment                  { return common.CommitmentConfirmed }
func (stubContractEvent) FilterID() uuid.UUID                            { return uuid.Nil }

func TestEventFilter_Matches(t *testing.T) {
	id := uuid.New()
	nodeID := uuid.New()
	name, err := NewName("transfers")
	require.NoError(t, err)

	t.Run("SpecificationDoesNotMatch", func(t *testing.T) {
		f, err := NewEventFilter(id, name, nodeID, ScopeGlobal, nil, matchingSpecification{matches: false}, nil, nil)
		require.NoError(t, err)

		assert.False(t, f.Matches(stubContractEvent{}))
	})

	t.Run("SpecificationMatches", func(t *testing.T) {
		f, err := NewEventFilter(id, name, nodeID, ScopeGlobal, nil, matchingSpecification{matches: true}, nil, nil)
		require.NoError(t, err)

		assert.True(t, f.Matches(stubContractEvent{}))
	})
}
