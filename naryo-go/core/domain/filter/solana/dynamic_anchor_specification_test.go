//go:build test

package solana

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
)

func TestNewDynamicAnchorSpecification(t *testing.T) {
	publicKey, err := NewPublicKeyParameterDefinition(0)
	require.NoError(t, err)
	amount, err := NewUintParameterDefinition(1, 64)
	require.NoError(t, err)
	definitions := []filter.ParameterDefinition{publicKey, amount}
	zero, negative, onAmount := 0, -1, 1

	t.Run("Valid", func(t *testing.T) {
		template, err := NewDynamicAnchorSpecification(AnchorSourceEmitCPI, &zero, &zero, "Issued", definitions)
		require.NoError(t, err)
		assert.Equal(t, StrategyAnchor, template.Strategy())
		assert.False(t, template.SupportsGlobalScope())
		assert.Equal(t, "Issued", template.EventName())
		assert.Equal(t, &zero, template.AddressPosition())
	})

	t.Run("ValidWithoutAddressPosition", func(t *testing.T) {
		template, err := NewDynamicAnchorSpecification(AnchorSourceEmitCPI, nil, nil, "Issued", definitions)
		require.NoError(t, err)
		assert.Nil(t, template.AddressPosition())
	})

	t.Run("NegativeAddressPosition", func(t *testing.T) {
		_, err := NewDynamicAnchorSpecification(AnchorSourceEmitCPI, &negative, nil, "Issued", definitions)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("InvalidSource", func(t *testing.T) {
		_, err := NewDynamicAnchorSpecification(AnchorSource("OTHER"), &zero, nil, "Issued", definitions)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("BlankEventName", func(t *testing.T) {
		_, err := NewDynamicAnchorSpecification(AnchorSourceEmitCPI, &zero, nil, "  ", definitions)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("AddressParameterPositionWithoutAccountAddressPosition", func(t *testing.T) {
		_, err := NewDynamicAnchorSpecification(AnchorSourceEmitCPI, nil, &zero, "Issued", definitions)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
		assert.ErrorContains(t, err, "requires AccountAddressPosition")
	})

	t.Run("AddressParameterPositionNotAnAddress", func(t *testing.T) {
		_, err := NewDynamicAnchorSpecification(AnchorSourceEmitCPI, &zero, &onAmount, "Issued", definitions)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})
}

// The two positions name parameters of different events (the parent's and the
// built filter's own), so each must reach its own destination even when they
// differ. Using the same value for both, as the other tests do, would hide a
// build that mixed them up.
func TestDynamicAnchorSpecification_Build_PositionsAreIndependent(t *testing.T) {
	first, err := NewPublicKeyParameterDefinition(0)
	require.NoError(t, err)
	second, err := NewPublicKeyParameterDefinition(1)
	require.NoError(t, err)
	definitions := []filter.ParameterDefinition{first, second}
	parentPosition, ownPosition := 5, 1
	address := "SomeMint"

	t.Run("BothSet", func(t *testing.T) {
		template, err := NewDynamicAnchorSpecification(AnchorSourceEmitCPI, &parentPosition, &ownPosition, "Issued", definitions)
		require.NoError(t, err)
		assert.Equal(t, &parentPosition, template.AddressPosition())

		built, err := template.Build(&address)

		require.NoError(t, err)
		spec := built.(AnchorSpecification)
		require.NotNil(t, spec.AddressParameterPosition)
		assert.Equal(t, ownPosition, *spec.AddressParameterPosition)
	})

	t.Run("OnlyParentPositionSet", func(t *testing.T) {
		template, err := NewDynamicAnchorSpecification(AnchorSourceEmitCPI, &parentPosition, nil, "Issued", definitions)
		require.NoError(t, err)

		built, err := template.Build(&address)

		require.NoError(t, err)
		spec := built.(AnchorSpecification)
		assert.Nil(t, spec.AddressParameterPosition, "the parent's position must not leak into the built specification")
		require.NotNil(t, spec.AccountAddress)
		assert.Equal(t, address, *spec.AccountAddress)
	})
}

func TestDynamicAnchorSpecification_Build(t *testing.T) {
	publicKey, err := NewPublicKeyParameterDefinition(0)
	require.NoError(t, err)
	definitions := []filter.ParameterDefinition{publicKey}
	zero := 0
	template, err := NewDynamicAnchorSpecification(AnchorSourceEmitCPI, &zero, &zero, "Issued", definitions)
	require.NoError(t, err)

	t.Run("SetsAccountAddress", func(t *testing.T) {
		address := "SomeMint"

		built, err := template.Build(&address)

		require.NoError(t, err)
		spec, ok := built.(AnchorSpecification)
		require.True(t, ok)
		assert.Equal(t, AnchorSourceEmitCPI, spec.Source)
		assert.Equal(t, template.EventName(), spec.EventName())
		assert.Equal(t, definitions, spec.Parameters)
		require.NotNil(t, spec.AccountAddress)
		assert.Equal(t, "SomeMint", *spec.AccountAddress)
		require.NotNil(t, spec.AddressParameterPosition)
		assert.Equal(t, 0, *spec.AddressParameterPosition)
		assert.Equal(t, []string{"SomeMint"}, spec.Addresses())
	})

	t.Run("WithoutAddress", func(t *testing.T) {
		built, err := template.Build(nil)

		assert.ErrorIs(t, err, domainerrors.ErrValidation, "an AddressParameterPosition needs an address to compare against")
		assert.Nil(t, built)
	})

	t.Run("WithoutAddressAndWithoutAddressParameterPosition", func(t *testing.T) {
		unrestricted, err := NewDynamicAnchorSpecification(AnchorSourceEmitCPI, nil, nil, "Issued", definitions)
		require.NoError(t, err)

		built, err := unrestricted.Build(nil)

		require.NoError(t, err)
		spec, ok := built.(AnchorSpecification)
		require.True(t, ok)
		assert.Nil(t, spec.AccountAddress)
		assert.Nil(t, spec.AddressParameterPosition)
	})

	t.Run("BlankAddress", func(t *testing.T) {
		blank := "  "

		built, err := template.Build(&blank)

		assert.ErrorIs(t, err, domainerrors.ErrValidation)
		assert.Nil(t, built)
	})

	t.Run("BuiltSpecificationsShareNoState", func(t *testing.T) {
		address := "SomeMint"
		first, err := template.Build(&address)
		require.NoError(t, err)
		firstSpec := first.(AnchorSpecification)

		firstSpec.Parameters[0] = nil
		*firstSpec.AddressParameterPosition = 5
		*firstSpec.AccountAddress = "Changed"

		second, err := template.Build(&address)
		require.NoError(t, err)
		secondSpec := second.(AnchorSpecification)
		assert.Equal(t, definitions, secondSpec.Parameters)
		assert.Equal(t, 0, *secondSpec.AddressParameterPosition)
		assert.Equal(t, "SomeMint", *secondSpec.AccountAddress)
		assert.Equal(t, "SomeMint", address, "the caller's address is not aliased either")
	})
}
