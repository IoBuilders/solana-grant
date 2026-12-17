//go:build test

package solana

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

func TestNewDynamicSplNativeSpecification(t *testing.T) {
	zero, negative := 0, -1

	t.Run("Valid", func(t *testing.T) {
		template, err := NewDynamicSplNativeSpecification(SplInstructionMintTo, &zero)
		require.NoError(t, err)
		assert.Equal(t, StrategySplNative, template.Strategy())
		assert.False(t, template.SupportsGlobalScope())
		assert.Equal(t, SplInstructionMintTo, template.EventName())
		assert.Equal(t, &zero, template.AddressPosition())
	})

	t.Run("ValidWithoutAddressPosition", func(t *testing.T) {
		template, err := NewDynamicSplNativeSpecification(SplInstructionMintTo, nil)
		require.NoError(t, err)
		assert.Nil(t, template.AddressPosition())
	})

	t.Run("NegativeAddressPosition", func(t *testing.T) {
		_, err := NewDynamicSplNativeSpecification(SplInstructionMintTo, &negative)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("UnknownInstruction", func(t *testing.T) {
		_, err := NewDynamicSplNativeSpecification("frobnicate", &zero)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})
}

func TestDynamicSplNativeSpecification_Build(t *testing.T) {
	zero := 0
	template, err := NewDynamicSplNativeSpecification(SplInstructionMintTo, &zero)
	require.NoError(t, err)

	t.Run("SetsMintAddress", func(t *testing.T) {
		address := "So11111111111111111111111111111111111111112"

		built, err := template.Build(&address)

		require.NoError(t, err)
		spec, ok := built.(SplNativeSpecification)
		require.True(t, ok)
		assert.Equal(t, SplInstructionMintTo, spec.Instruction)
		assert.Equal(t, template.EventName(), spec.EventName())
		require.NotNil(t, spec.MintAddress)
		assert.Equal(t, address, *spec.MintAddress)

		*spec.MintAddress = "Changed"
		assert.Equal(t, "So11111111111111111111111111111111111111112", address, "the caller's address is not aliased")
	})

	t.Run("WithoutAddress", func(t *testing.T) {
		built, err := template.Build(nil)

		require.NoError(t, err)
		spec, ok := built.(SplNativeSpecification)
		require.True(t, ok)
		assert.Equal(t, SplInstructionMintTo, spec.Instruction)
		assert.Nil(t, spec.MintAddress)
	})

	t.Run("BlankAddress", func(t *testing.T) {
		blank := "  "

		built, err := template.Build(&blank)

		assert.ErrorIs(t, err, domainerrors.ErrValidation)
		assert.Nil(t, built)
	})
}
