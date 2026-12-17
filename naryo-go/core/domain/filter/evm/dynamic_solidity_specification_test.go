//go:build test

package evm

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
)

func TestNewDynamicSoliditySpecification(t *testing.T) {
	address, err := NewAddressParameterDefinition(0)
	require.NoError(t, err)
	amount, err := NewUintParameterDefinition(1, 256)
	require.NoError(t, err)
	definitions := []filter.ParameterDefinition{address, amount}

	t.Run("Valid", func(t *testing.T) {
		template, err := NewDynamicSoliditySpecification("Transfer", definitions)
		require.NoError(t, err)
		assert.Equal(t, StrategySolidity, template.Strategy())
		assert.True(t, template.SupportsGlobalScope())
		assert.Equal(t, "Transfer", template.EventName())
		assert.Equal(t, definitions, template.Parameters)
		assert.Nil(t, template.AddressPosition())
	})

	t.Run("NoParameters", func(t *testing.T) {
		template, err := NewDynamicSoliditySpecification("Ping", nil)
		require.NoError(t, err)
		assert.Empty(t, template.Parameters)
	})

	t.Run("BlankEventName", func(t *testing.T) {
		_, err := NewDynamicSoliditySpecification("  ", definitions)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("DuplicateParameterPosition", func(t *testing.T) {
		duplicate, err := NewAddressParameterDefinition(1)
		require.NoError(t, err)
		_, err = NewDynamicSoliditySpecification("Transfer", []filter.ParameterDefinition{address, amount, duplicate})
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})
}

func TestDynamicSoliditySpecification_Build(t *testing.T) {
	address, err := NewAddressParameterDefinition(0)
	require.NoError(t, err)
	definitions := []filter.ParameterDefinition{address}
	template, err := NewDynamicSoliditySpecification("Transfer", definitions)
	require.NoError(t, err)

	t.Run("BuildsSoliditySpecification", func(t *testing.T) {
		built, err := template.Build(nil)

		require.NoError(t, err)
		spec, ok := built.(SoliditySpecification)
		require.True(t, ok)
		assert.Equal(t, StrategySolidity, spec.Strategy())
		assert.Equal(t, template.EventName(), spec.EventName())
		assert.Equal(t, definitions, spec.Parameters)
	})

	t.Run("BuiltSpecificationsShareNoState", func(t *testing.T) {
		first, err := template.Build(nil)
		require.NoError(t, err)
		first.(SoliditySpecification).Parameters[0] = nil

		second, err := template.Build(nil)
		require.NoError(t, err)
		assert.Equal(t, definitions, second.(SoliditySpecification).Parameters)
		assert.Equal(t, definitions, template.Parameters)
	})
}
