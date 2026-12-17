//go:build test

package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter/solana"
)

func TestParseAnchorSignature(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		eventName, params, err := parseAnchorSignature("Transfer(uint16,string,bytes)")

		require.NoError(t, err)
		assert.Equal(t, "Transfer", eventName)
		require.Len(t, params, 3)
		uintDef, ok := params[0].(solana.UintParameterDefinition)
		require.True(t, ok)
		assert.Equal(t, 16, uintDef.BitSize)
		assert.IsType(t, filter.StringParameterDefinition{}, params[1])
		assert.IsType(t, filter.BytesParameterDefinition{}, params[2])
	})

	t.Run("TrimsWhitespaceAroundTypes", func(t *testing.T) {
		eventName, params, err := parseAnchorSignature("Transfer( uint16 , string , bytes )")

		require.NoError(t, err)
		assert.Equal(t, "Transfer", eventName)
		require.Len(t, params, 3)
		assert.IsType(t, solana.UintParameterDefinition{}, params[0])
		assert.IsType(t, filter.StringParameterDefinition{}, params[1])
		assert.IsType(t, filter.BytesParameterDefinition{}, params[2])
	})

	t.Run("EmptyParamsList", func(t *testing.T) {
		eventName, params, err := parseAnchorSignature("Ping()")

		require.NoError(t, err)
		assert.Equal(t, "Ping", eventName)
		assert.Empty(t, params)
	})

	t.Run("MissingParensIsAnError", func(t *testing.T) {
		_, _, err := parseAnchorSignature("Ping")

		assert.ErrorContains(t, err, "invalid signature")
	})

	t.Run("UnsupportedTypeIsAnError", func(t *testing.T) {
		_, _, err := parseAnchorSignature("Transfer(foo)")

		assert.ErrorContains(t, err, `unsupported parameter type "foo"`)
	})

	t.Run("DynamicArrayType", func(t *testing.T) {
		_, params, err := parseAnchorSignature("Transfer(uint16[])")

		require.NoError(t, err)
		require.Len(t, params, 1)
		arrDef, ok := params[0].(filter.ArrayParameterDefinition)
		require.True(t, ok)
		assert.Nil(t, arrDef.Length)
		uintDef, ok := arrDef.Element.(solana.UintParameterDefinition)
		require.True(t, ok)
		assert.Equal(t, 16, uintDef.BitSize)
	})

	t.Run("FixedArrayType", func(t *testing.T) {
		_, params, err := parseAnchorSignature("Transfer(uint16[4])")

		require.NoError(t, err)
		require.Len(t, params, 1)
		arrDef, ok := params[0].(filter.ArrayParameterDefinition)
		require.True(t, ok)
		require.NotNil(t, arrDef.Length)
		assert.Equal(t, 4, *arrDef.Length)
	})

	t.Run("NestedArrayType", func(t *testing.T) {
		_, params, err := parseAnchorSignature("Transfer(uint64[][])")

		require.NoError(t, err)
		require.Len(t, params, 1)
		outer, ok := params[0].(filter.ArrayParameterDefinition)
		require.True(t, ok)
		assert.Nil(t, outer.Length)
		_, ok = outer.Element.(filter.ArrayParameterDefinition)
		assert.True(t, ok)
	})

	t.Run("TupleType", func(t *testing.T) {
		_, params, err := parseAnchorSignature("Transfer((uint64,bool),string)")

		require.NoError(t, err)
		require.Len(t, params, 2)
		structDef, ok := params[0].(filter.StructParameterDefinition)
		require.True(t, ok)
		require.Len(t, structDef.Fields, 2)
		assert.IsType(t, solana.UintParameterDefinition{}, structDef.Fields[0])
		assert.IsType(t, filter.BoolParameterDefinition{}, structDef.Fields[1])
		assert.IsType(t, filter.StringParameterDefinition{}, params[1])
	})

	t.Run("ArrayOfTupleType", func(t *testing.T) {
		_, params, err := parseAnchorSignature("Transfer((uint64,bool)[])")

		require.NoError(t, err)
		require.Len(t, params, 1)
		arrDef, ok := params[0].(filter.ArrayParameterDefinition)
		require.True(t, ok)
		assert.IsType(t, filter.StructParameterDefinition{}, arrDef.Element)
	})

	t.Run("TupleOfArrayType", func(t *testing.T) {
		_, params, err := parseAnchorSignature("Transfer((uint64[],bool))")

		require.NoError(t, err)
		require.Len(t, params, 1)
		structDef, ok := params[0].(filter.StructParameterDefinition)
		require.True(t, ok)
		require.Len(t, structDef.Fields, 2)
		assert.IsType(t, filter.ArrayParameterDefinition{}, structDef.Fields[0])
	})

	t.Run("UnbalancedBracketIsAnError", func(t *testing.T) {
		_, _, err := parseAnchorSignature("Transfer(uint16[)")

		assert.Error(t, err)
	})

	t.Run("UnbalancedParenIsAnError", func(t *testing.T) {
		_, _, err := parseAnchorSignature("Transfer((uint64,bool)")

		assert.Error(t, err)
	})

	t.Run("OptionType", func(t *testing.T) {
		_, params, err := parseAnchorSignature("Transfer(option<string>,pubkey)")

		require.NoError(t, err)
		require.Len(t, params, 2)
		optDef, ok := params[0].(solana.OptionParameterDefinition)
		require.True(t, ok)
		assert.IsType(t, filter.StringParameterDefinition{}, optDef.Inner)
		assert.IsType(t, solana.PublicKeyParameterDefinition{}, params[1])
	})

	t.Run("EnumTypeKeepsFollowingParams", func(t *testing.T) {
		_, params, err := parseAnchorSignature("SubscriptionRequested(address,uint8[16],address,address,enum<Subscription(enum<OnChain(uint8,uint8),OffChain>),Redemption(uint8,uint8)>,uint64,option<uint64>)")

		require.NoError(t, err)
		require.Len(t, params, 7)
		enumDef, ok := params[4].(solana.EnumParameterDefinition)
		require.True(t, ok)
		assert.Equal(t, 4, enumDef.Position())
		assert.Len(t, enumDef.Variants, 2)
		assert.IsType(t, solana.UintParameterDefinition{}, params[5])
		assert.Equal(t, 5, params[5].Position())
		assert.IsType(t, solana.OptionParameterDefinition{}, params[6])
	})
}

func TestParseAnchorParameterType(t *testing.T) {
	t.Run("Scalars", func(t *testing.T) {
		bd, err := parseAnchorParameterType("bool", 0)
		require.NoError(t, err)
		assert.IsType(t, filter.BoolParameterDefinition{}, bd)

		sd, err := parseAnchorParameterType("string", 0)
		require.NoError(t, err)
		assert.IsType(t, filter.StringParameterDefinition{}, sd)

		ad, err := parseAnchorParameterType("address", 0)
		require.NoError(t, err)
		assert.IsType(t, solana.PublicKeyParameterDefinition{}, ad)

		pkd, err := parseAnchorParameterType("pubkey", 0)
		require.NoError(t, err)
		assert.IsType(t, solana.PublicKeyParameterDefinition{}, pkd)

		byd, err := parseAnchorParameterType("bytes", 0)
		require.NoError(t, err)
		assert.IsType(t, filter.BytesParameterDefinition{}, byd)

		bfd, err := parseAnchorParameterType("bytes32", 0)
		require.NoError(t, err)
		bf, ok := bfd.(filter.BytesFixedParameterDefinition)
		require.True(t, ok)
		assert.Equal(t, 32, bf.ByteLength)

		ud, err := parseAnchorParameterType("uint16", 0)
		require.NoError(t, err)
		u, ok := ud.(solana.UintParameterDefinition)
		require.True(t, ok)
		assert.Equal(t, 16, u.BitSize)

		id, err := parseAnchorParameterType("int64", 0)
		require.NoError(t, err)
		in, ok := id.(solana.IntParameterDefinition)
		require.True(t, ok)
		assert.Equal(t, 64, in.BitSize)

		fd, err := parseAnchorParameterType("float32", 0)
		require.NoError(t, err)
		f, ok := fd.(solana.FloatParameterDefinition)
		require.True(t, ok)
		assert.Equal(t, 32, f.BitSize)
	})

	t.Run("OptionOfScalar", func(t *testing.T) {
		def, err := parseAnchorParameterType("option<string>", 0)
		require.NoError(t, err)
		optDef, ok := def.(solana.OptionParameterDefinition)
		require.True(t, ok)
		assert.IsType(t, filter.StringParameterDefinition{}, optDef.Inner)
	})

	t.Run("OptionOfArray", func(t *testing.T) {
		def, err := parseAnchorParameterType("option<uint64[]>", 0)
		require.NoError(t, err)
		optDef, ok := def.(solana.OptionParameterDefinition)
		require.True(t, ok)
		assert.IsType(t, filter.ArrayParameterDefinition{}, optDef.Inner)
	})

	t.Run("OptionOfTuple", func(t *testing.T) {
		def, err := parseAnchorParameterType("option<(uint64,bool)>", 0)
		require.NoError(t, err)
		optDef, ok := def.(solana.OptionParameterDefinition)
		require.True(t, ok)
		assert.IsType(t, filter.StructParameterDefinition{}, optDef.Inner)
	})

	t.Run("NestedOption", func(t *testing.T) {
		def, err := parseAnchorParameterType("option<option<string>>", 0)
		require.NoError(t, err)
		outer, ok := def.(solana.OptionParameterDefinition)
		require.True(t, ok)
		inner, ok := outer.Inner.(solana.OptionParameterDefinition)
		require.True(t, ok)
		assert.IsType(t, filter.StringParameterDefinition{}, inner.Inner)
	})

	t.Run("OptionOfInvalidTypeIsAnError", func(t *testing.T) {
		_, err := parseAnchorParameterType("option<foo>", 0)
		assert.ErrorContains(t, err, `unsupported parameter type "foo"`)
	})

	t.Run("EmptyOptionIsAnError", func(t *testing.T) {
		_, err := parseAnchorParameterType("option<>", 0)
		assert.Error(t, err)
	})

	t.Run("EnumWithDataAndNesting", func(t *testing.T) {
		def, err := parseAnchorParameterType("enum<Subscription(enum<OnChain(uint8,uint8),OffChain>),Redemption(uint8,uint8)>", 3)
		require.NoError(t, err)
		orderType, ok := def.(solana.EnumParameterDefinition)
		require.True(t, ok)
		assert.Equal(t, 3, orderType.Position())
		require.Len(t, orderType.Variants, 2)

		// Subscription(SubscriptionPayment)
		require.Len(t, orderType.Variants[0], 1)
		payment, ok := orderType.Variants[0][0].(solana.EnumParameterDefinition)
		require.True(t, ok)
		require.Len(t, payment.Variants, 2)
		assert.Len(t, payment.Variants[0], 2) // OnChain(uint8,uint8)
		assert.Empty(t, payment.Variants[1])  // OffChain

		// Redemption(uint8,uint8): field positions restart within the variant
		require.Len(t, orderType.Variants[1], 2)
		assert.Equal(t, 0, orderType.Variants[1][0].Position())
		assert.Equal(t, 1, orderType.Variants[1][1].Position())
	})

	t.Run("EnumUnitVariants", func(t *testing.T) {
		def, err := parseAnchorParameterType("enum<Whitelist,Blacklist()>", 0)
		require.NoError(t, err)
		enumDef, ok := def.(solana.EnumParameterDefinition)
		require.True(t, ok)
		require.Len(t, enumDef.Variants, 2)
		assert.Empty(t, enumDef.Variants[0])
		assert.Empty(t, enumDef.Variants[1])
	})

	t.Run("EnumWithCompoundFields", func(t *testing.T) {
		def, err := parseAnchorParameterType("enum<A(option<(uint64,bool)>,uint8[]),B>", 0)
		require.NoError(t, err)
		enumDef, ok := def.(solana.EnumParameterDefinition)
		require.True(t, ok)
		require.Len(t, enumDef.Variants[0], 2)
		assert.IsType(t, solana.OptionParameterDefinition{}, enumDef.Variants[0][0])
		assert.IsType(t, filter.ArrayParameterDefinition{}, enumDef.Variants[0][1])
	})

	t.Run("OptionOfEnum", func(t *testing.T) {
		def, err := parseAnchorParameterType("option<enum<A(uint8),B>>", 0)
		require.NoError(t, err)
		optDef, ok := def.(solana.OptionParameterDefinition)
		require.True(t, ok)
		assert.IsType(t, solana.EnumParameterDefinition{}, optDef.Inner)
	})

	t.Run("ArrayOfEnum", func(t *testing.T) {
		def, err := parseAnchorParameterType("enum<A(uint8),B>[]", 0)
		require.NoError(t, err)
		arrDef, ok := def.(filter.ArrayParameterDefinition)
		require.True(t, ok)
		assert.IsType(t, solana.EnumParameterDefinition{}, arrDef.Element)
	})

	invalidEnums := map[string]string{
		"Empty":              "enum<>",
		"EmptyVariant":       "enum<A,>",
		"InvalidVariantName": "enum<1A(uint8)>",
		"InvalidFieldType":   "enum<A(foo)>",
		"Unbalanced":         "enum<A(uint8>",
	}
	for name, token := range invalidEnums {
		t.Run("InvalidEnum_"+name, func(t *testing.T) {
			_, err := parseAnchorParameterType(token, 0)
			assert.Error(t, err)
		})
	}

	invalid := []string{
		"bytes0", "bytesabc", "bytes-1",
		"uint", "uintabc", "uint256", // width now required and must be a valid Solana bit size
		"int", "intabc",
		"float", "floatabc",
		"foo", "",
	}
	for _, token := range invalid {
		t.Run("Invalid_"+token, func(t *testing.T) {
			_, err := parseAnchorParameterType(token, 0)
			assert.Error(t, err)
		})
	}
}

func TestSplitTopLevel(t *testing.T) {
	t.Run("Simple", func(t *testing.T) {
		tokens, err := splitTopLevel("uint64,bool,string")
		require.NoError(t, err)
		assert.Equal(t, []string{"uint64", "bool", "string"}, tokens)
	})

	t.Run("NestedTupleNotSplit", func(t *testing.T) {
		tokens, err := splitTopLevel("(uint64,bool),string")
		require.NoError(t, err)
		assert.Equal(t, []string{"(uint64,bool)", "string"}, tokens)
	})

	t.Run("NestedArrayNotSplit", func(t *testing.T) {
		tokens, err := splitTopLevel("uint64[4],bool")
		require.NoError(t, err)
		assert.Equal(t, []string{"uint64[4]", "bool"}, tokens)
	})

	t.Run("NestedAngleNotSplit", func(t *testing.T) {
		tokens, err := splitTopLevel("enum<A(uint8),B>,option<(uint64,bool)>,string")
		require.NoError(t, err)
		assert.Equal(t, []string{"enum<A(uint8),B>", "option<(uint64,bool)>", "string"}, tokens)
	})

	t.Run("UnbalancedIsAnError", func(t *testing.T) {
		_, err := splitTopLevel("(uint64,bool")
		assert.Error(t, err)
	})

	t.Run("ExtraClosingIsAnError", func(t *testing.T) {
		_, err := splitTopLevel("uint64)")
		assert.Error(t, err)
	})
}
