//go:build test

package evm

import (
	"math/big"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
)

func TestNewSoliditySpecification(t *testing.T) {
	uintDef, err := NewUintParameterDefinition(0, 256)
	require.NoError(t, err)
	addressDef, err := NewAddressParameterDefinition(1)
	require.NoError(t, err)

	t.Run("Valid", func(t *testing.T) {
		defs := []filter.ParameterDefinition{uintDef, addressDef}
		spec, err := NewSoliditySpecification("Transfer", defs)
		require.NoError(t, err)
		assert.Equal(t, StrategySolidity, spec.Strategy())
		assert.True(t, spec.SupportsGlobalScope())
		assert.Equal(t, "Transfer", spec.EventName())
		assert.Equal(t, defs, spec.Parameters)
		assert.Nil(t, spec.Addresses())
	})

	t.Run("NoParameters", func(t *testing.T) {
		spec, err := NewSoliditySpecification("Ping", nil)
		require.NoError(t, err)
		assert.Empty(t, spec.Parameters)
	})

	t.Run("EmptyEventName", func(t *testing.T) {
		_, err := NewSoliditySpecification("", nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("BlankEventName", func(t *testing.T) {
		_, err := NewSoliditySpecification("   ", nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("DuplicateParameterPosition", func(t *testing.T) {
		duplicate, err := NewAddressParameterDefinition(0)
		require.NoError(t, err)
		_, err = NewSoliditySpecification("Transfer", []filter.ParameterDefinition{uintDef, duplicate})
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})
}

// stubContractEvent is a hand-written ContractEvent test double.
type stubContractEvent struct {
	eventName  string
	parameters []parameter.ContractEventParameter
}

func (stubContractEvent) EventID() uuid.UUID                               { return uuid.New() }
func (stubContractEvent) EventType() event.Type                            { return event.TypeContract }
func (stubContractEvent) NodeID() uuid.UUID                                { return uuid.Nil }
func (e stubContractEvent) Parameters() []parameter.ContractEventParameter { return e.parameters }
func (e stubContractEvent) EventName() string                              { return e.eventName }
func (stubContractEvent) Commitment() common.Commitment                    { return "" }
func (stubContractEvent) FilterID() uuid.UUID                              { return uuid.Nil }

func TestSoliditySpecification_Matches(t *testing.T) {
	value, err := parameter.NewEvmUintParameter(0, big.NewInt(100), 256)
	require.NoError(t, err)
	to, err := parameter.NewEvmAddressParameter(1, "0x00000000000000000000000000000000000000aa")
	require.NoError(t, err)

	uintDef, err := NewUintParameterDefinition(0, 256)
	require.NoError(t, err)
	addressDef, err := NewAddressParameterDefinition(1)
	require.NoError(t, err)
	spec, err := NewSoliditySpecification("Transfer", []filter.ParameterDefinition{uintDef, addressDef})
	require.NoError(t, err)

	t.Run("MatchesByNameAndParameters", func(t *testing.T) {
		e := stubContractEvent{eventName: "Transfer", parameters: []parameter.ContractEventParameter{value, to}}
		assert.True(t, spec.Matches(e))
	})

	t.Run("MatchesParametersInAnyOrder", func(t *testing.T) {
		e := stubContractEvent{eventName: "Transfer", parameters: []parameter.ContractEventParameter{to, value}}
		assert.True(t, spec.Matches(e))
	})

	t.Run("NameMismatch", func(t *testing.T) {
		e := stubContractEvent{eventName: "Approval", parameters: []parameter.ContractEventParameter{value, to}}
		assert.False(t, spec.Matches(e))
	})

	t.Run("ParameterCountMismatch", func(t *testing.T) {
		e := stubContractEvent{eventName: "Transfer", parameters: []parameter.ContractEventParameter{value}}
		assert.False(t, spec.Matches(e))
	})

	t.Run("ParameterTypeMismatch", func(t *testing.T) {
		mismatched, err := parameter.NewStringParameter(1, "not-an-address")
		require.NoError(t, err)
		e := stubContractEvent{eventName: "Transfer", parameters: []parameter.ContractEventParameter{value, mismatched}}
		assert.False(t, spec.Matches(e))
	})

	t.Run("NoParametersSpecMatchesNoParameters", func(t *testing.T) {
		noParameters, err := NewSoliditySpecification("Ping", nil)
		require.NoError(t, err)
		e := stubContractEvent{eventName: "Ping", parameters: []parameter.ContractEventParameter{}}
		assert.True(t, noParameters.Matches(e))
	})
}
