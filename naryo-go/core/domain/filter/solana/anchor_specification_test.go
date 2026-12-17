//go:build test

package solana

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

func ptr(s string) *string { return &s }

func TestNewAnchorSpecification(t *testing.T) {
	accountAddress := ptr("testAccountAddress")
	eventName := "testEventName"

	t.Run("Valid", func(t *testing.T) {
		spec, err := NewAnchorSpecification(AnchorSourceEmitCPI, accountAddress, nil, eventName, nil)
		assert.NoError(t, err)
		assert.Equal(t, StrategyAnchor, spec.Strategy())
		assert.False(t, spec.SupportsGlobalScope())
		assert.Equal(t, AnchorSourceEmitCPI, spec.Source)
		assert.Equal(t, accountAddress, spec.AccountAddress)
		assert.Equal(t, eventName, spec.EventName())
	})

	t.Run("NilAccountAddress", func(t *testing.T) {
		spec, err := NewAnchorSpecification(AnchorSourceEmitCPI, nil, nil, eventName, nil)
		require.NoError(t, err)
		assert.Nil(t, spec.AccountAddress)
	})

	t.Run("InvalidSource", func(t *testing.T) {
		_, err := NewAnchorSpecification(AnchorSource("LOGS"), accountAddress, nil, eventName, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("EmptySource", func(t *testing.T) {
		_, err := NewAnchorSpecification("", accountAddress, nil, eventName, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("BlankAccountAddress", func(t *testing.T) {
		_, err := NewAnchorSpecification(AnchorSourceEmitCPI, ptr(""), nil, eventName, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("EmptyEventName", func(t *testing.T) {
		_, err := NewAnchorSpecification(AnchorSourceEmitCPI, accountAddress, nil, "", nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("DuplicateParameterPosition", func(t *testing.T) {
		uintDef, err := NewUintParameterDefinition(0, 64)
		require.NoError(t, err)
		stringDef, err := filter.NewStringParameterDefinition(0)
		require.NoError(t, err)
		defs := []filter.ParameterDefinition{uintDef, stringDef}
		_, err = NewAnchorSpecification(AnchorSourceEmitCPI, accountAddress, nil, eventName, defs)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})
}

// stubContractEvent is a hand-written ContractEvent test double.
type stubContractEvent struct {
	eventName  string
	commitment common.Commitment
	parameters []parameter.ContractEventParameter
}

func (stubContractEvent) EventID() uuid.UUID                               { return uuid.New() }
func (stubContractEvent) EventType() event.Type                            { return event.TypeContract }
func (stubContractEvent) NodeID() uuid.UUID                                { return uuid.Nil }
func (e stubContractEvent) Parameters() []parameter.ContractEventParameter { return e.parameters }
func (e stubContractEvent) EventName() string                              { return e.eventName }
func (e stubContractEvent) Commitment() common.Commitment                  { return e.commitment }
func (stubContractEvent) FilterID() uuid.UUID                              { return uuid.Nil }

func TestAnchorSpecification_Matches(t *testing.T) {
	amount, err := parameter.NewSolanaUintParameter(0, big.NewInt(100), 64)
	require.NoError(t, err)
	from, err := parameter.NewSolanaPublicKeyParameter(1, "Account1")
	require.NoError(t, err)

	uintDef, err := NewUintParameterDefinition(0, 64)
	require.NoError(t, err)
	publicKeyDef, err := NewPublicKeyParameterDefinition(1)
	require.NoError(t, err)
	defs := []filter.ParameterDefinition{uintDef, publicKeyDef}
	spec, err := NewAnchorSpecification(AnchorSourceEmitCPI, ptr("SomeAccount"), nil, "Transfer", defs)
	require.NoError(t, err)

	t.Run("MatchesByNameAndParameters", func(t *testing.T) {
		e := stubContractEvent{eventName: "Transfer", parameters: []parameter.ContractEventParameter{amount, from}}
		assert.True(t, spec.Matches(e))
	})

	t.Run("NameMismatch", func(t *testing.T) {
		e := stubContractEvent{eventName: "Burn", parameters: []parameter.ContractEventParameter{amount, from}}
		assert.False(t, spec.Matches(e))
	})

	t.Run("ParameterCountMismatch", func(t *testing.T) {
		e := stubContractEvent{eventName: "Transfer", parameters: []parameter.ContractEventParameter{amount}}
		assert.False(t, spec.Matches(e))
	})

	t.Run("ParameterTypeMismatch", func(t *testing.T) {
		mismatched, err := parameter.NewStringParameter(1, "not-a-key")
		require.NoError(t, err)
		e := stubContractEvent{eventName: "Transfer", parameters: []parameter.ContractEventParameter{amount, mismatched}}
		assert.False(t, spec.Matches(e))
	})

	t.Run("DiscriminatorOnlySpecMatchesNoParameters", func(t *testing.T) {
		discriminatorOnly, err := NewAnchorSpecification(AnchorSourceEmitCPI, ptr("SomeAccount"), nil, "Ping", nil)
		require.NoError(t, err)
		e := stubContractEvent{eventName: "Ping", parameters: []parameter.ContractEventParameter{}}
		assert.True(t, discriminatorOnly.Matches(e))
	})
}

func TestNewAnchorSpecification_AddressParameterPosition(t *testing.T) {
	publicKeyDef, err := NewPublicKeyParameterDefinition(0)
	require.NoError(t, err)
	stringDef, err := filter.NewStringParameterDefinition(1)
	require.NoError(t, err)
	uintDef, err := NewUintParameterDefinition(2, 64)
	require.NoError(t, err)
	defs := []filter.ParameterDefinition{publicKeyDef, stringDef, uintDef}
	position := func(i int) *int { return &i }

	t.Run("PublicKeyParameter", func(t *testing.T) {
		spec, err := NewAnchorSpecification(AnchorSourceEmitCPI, ptr("Mint"), position(0), "Issued", defs)
		require.NoError(t, err)
		require.NotNil(t, spec.AddressParameterPosition)
		assert.Equal(t, 0, *spec.AddressParameterPosition)
	})

	t.Run("StringParameter", func(t *testing.T) {
		_, err := NewAnchorSpecification(AnchorSourceEmitCPI, ptr("Mint"), position(1), "Issued", defs)
		assert.NoError(t, err)
	})

	t.Run("WithoutAccountAddress", func(t *testing.T) {
		_, err := NewAnchorSpecification(AnchorSourceEmitCPI, nil, position(0), "Issued", defs)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
		assert.ErrorContains(t, err, "requires AccountAddress")
	})

	t.Run("NilPositionIsUnchanged", func(t *testing.T) {
		spec, err := NewAnchorSpecification(AnchorSourceEmitCPI, ptr("Mint"), nil, "Issued", defs)
		require.NoError(t, err)
		assert.Nil(t, spec.AddressParameterPosition)
	})

	t.Run("NegativePosition", func(t *testing.T) {
		_, err := NewAnchorSpecification(AnchorSourceEmitCPI, ptr("Mint"), position(-1), "Issued", defs)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("NoParameterAtPosition", func(t *testing.T) {
		_, err := NewAnchorSpecification(AnchorSourceEmitCPI, ptr("Mint"), position(9), "Issued", defs)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("PositionWithoutParameters", func(t *testing.T) {
		_, err := NewAnchorSpecification(AnchorSourceEmitCPI, ptr("Mint"), position(0), "Issued", nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("ParameterCannotCarryAnAddress", func(t *testing.T) {
		_, err := NewAnchorSpecification(AnchorSourceEmitCPI, ptr("Mint"), position(2), "Issued", defs)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})
}
