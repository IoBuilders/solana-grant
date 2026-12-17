//go:build test

package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter/evm"
)

func TestParseSoliditySignature(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		eventName, params, err := parseSoliditySignature("Transfer(address,address,uint256)")

		require.NoError(t, err)
		assert.Equal(t, "Transfer", eventName)
		require.Len(t, params, 3)
		assert.IsType(t, evm.AddressParameterDefinition{}, params[0])
		assert.IsType(t, evm.AddressParameterDefinition{}, params[1])
		uintDef, ok := params[2].(evm.UintParameterDefinition)
		require.True(t, ok)
		assert.Equal(t, 256, uintDef.BitSize)
		assert.Equal(t, []int{0, 1, 2}, []int{params[0].Position(), params[1].Position(), params[2].Position()})
	})

	t.Run("EmptyParamsList", func(t *testing.T) {
		eventName, params, err := parseSoliditySignature("Paused()")

		require.NoError(t, err)
		assert.Equal(t, "Paused", eventName)
		assert.Empty(t, params)
	})

	t.Run("InvalidFormat", func(t *testing.T) {
		_, _, err := parseSoliditySignature("Transfer")
		assert.ErrorContains(t, err, "expected format Name(type1,type2,...)")
	})

	t.Run("UnsupportedTypeIsAnError", func(t *testing.T) {
		_, _, err := parseSoliditySignature("Transfer(address,pubkey)")
		assert.ErrorContains(t, err, `unsupported parameter type "pubkey"`)
	})
}

func TestParseSolidityParameterType(t *testing.T) {
	t.Run("Scalars", func(t *testing.T) {
		tests := map[string]any{
			"bool":    filter.BoolParameterDefinition{},
			"string":  filter.StringParameterDefinition{},
			"address": evm.AddressParameterDefinition{},
			"bytes":   filter.BytesParameterDefinition{},
			"bytes32": filter.BytesFixedParameterDefinition{},
			"uint8":   evm.UintParameterDefinition{},
			"int128":  evm.IntParameterDefinition{},
		}
		for token, want := range tests {
			def, err := parseSolidityParameterType(token, 0)
			require.NoError(t, err, token)
			assert.IsType(t, want, def, token)
		}
	})

	t.Run("BareIntegersAre256Bits", func(t *testing.T) {
		uintDef, err := parseSolidityParameterType("uint", 0)
		require.NoError(t, err)
		assert.Equal(t, 256, uintDef.(evm.UintParameterDefinition).BitSize)

		intDef, err := parseSolidityParameterType("int", 0)
		require.NoError(t, err)
		assert.Equal(t, 256, intDef.(evm.IntParameterDefinition).BitSize)
	})

	t.Run("FixedBytesLength", func(t *testing.T) {
		def, err := parseSolidityParameterType("bytes4", 0)
		require.NoError(t, err)
		assert.Equal(t, 4, def.(filter.BytesFixedParameterDefinition).ByteLength)
	})

	t.Run("DynamicArray", func(t *testing.T) {
		def, err := parseSolidityParameterType("address[]", 1)
		require.NoError(t, err)
		array, ok := def.(filter.ArrayParameterDefinition)
		require.True(t, ok)
		assert.Equal(t, 1, array.Position())
		assert.IsType(t, evm.AddressParameterDefinition{}, array.Element)
		assert.Nil(t, array.Length)
	})

	t.Run("FixedArrayOfTuples", func(t *testing.T) {
		def, err := parseSolidityParameterType("(address,uint256)[2]", 0)
		require.NoError(t, err)
		array, ok := def.(filter.ArrayParameterDefinition)
		require.True(t, ok)
		require.NotNil(t, array.Length)
		assert.Equal(t, 2, *array.Length)
		tuple, ok := array.Element.(filter.StructParameterDefinition)
		require.True(t, ok)
		require.Len(t, tuple.Fields, 2)
		assert.IsType(t, evm.AddressParameterDefinition{}, tuple.Fields[0])
		assert.IsType(t, evm.UintParameterDefinition{}, tuple.Fields[1])
	})

	t.Run("Invalid", func(t *testing.T) {
		for _, token := range []string{
			"pubkey", "option<string>", "float64", // Solana-only types
			"bytes0", "bytes33", "bytesX",
			"uint7", "uint264", "uintX",
			"int0", "int512",
			"address[0]", "(address,uint256",
		} {
			_, err := parseSolidityParameterType(token, 0)
			assert.Error(t, err, token)
		}
	})
}
