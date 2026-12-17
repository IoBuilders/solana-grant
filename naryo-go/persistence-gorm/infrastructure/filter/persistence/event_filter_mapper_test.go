//go:build test

package filterpersistence

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter/solana"
)

const (
	testAddress        = "So11111111111111111111111111111111111111112"
	testProgramAddress = "TokenkegQfeZyiNwAJbNbGKPFXCWuBvf9Ss623VQ5DA"
)

func mustEventFilter(t *testing.T, specification filter.Specification) filter.EventFilter {
	t.Helper()
	program := testProgramAddress
	f, err := filter.NewEventFilter(uuid.New(), filter.Name("event-filter"), uuid.New(), filter.ScopeContract, &program, specification, nil, nil)
	require.NoError(t, err)
	return *f
}

func TestFromEventFilterDomain(t *testing.T) {
	definition, err := solana.NewPublicKeyParameterDefinition(0)
	require.NoError(t, err)
	anchor, err := solana.NewAnchorSpecification(solana.AnchorSourceEmitCPI, nil, nil, "MintDeployed", []filter.ParameterDefinition{definition})
	require.NoError(t, err)

	t.Run("Anchor", func(t *testing.T) {
		domain := mustEventFilter(t, anchor)

		persistence := FromEventFilterDomain(domain)

		require.NotNil(t, persistence.AnchorSpecification)
		assert.Nil(t, persistence.SplNativeSpecification)
		assert.Equal(t, string(solana.AnchorSourceEmitCPI), persistence.AnchorSpecification.Source)
		assert.Equal(t, "MintDeployed", persistence.AnchorSpecification.EventName)
		assert.Equal(t, domain.ID(), persistence.AnchorSpecification.FilterID)
		assert.Len(t, persistence.AnchorSpecification.Parameters, 1)
	})

	t.Run("AnchorWithAddress", func(t *testing.T) {
		address := testAddress
		withAddress, err := solana.NewAnchorSpecification(
			solana.AnchorSourceEmitCPI, &address, nil, "MintDeployed", []filter.ParameterDefinition{definition},
		)
		require.NoError(t, err)
		domain := mustEventFilter(t, withAddress)

		persistence := FromEventFilterDomain(domain)

		require.NotNil(t, persistence.AnchorSpecification)
		require.NotNil(t, persistence.AnchorSpecification.AccountAddress)
		assert.Equal(t, testAddress, *persistence.AnchorSpecification.AccountAddress)
	})

	t.Run("AnchorWithAddressParameterPosition", func(t *testing.T) {
		position := 0
		address := testAddress
		withAddress, err := solana.NewAnchorSpecification(
			solana.AnchorSourceEmitCPI, &address, &position, "Issued", []filter.ParameterDefinition{definition},
		)
		require.NoError(t, err)

		persistence := FromEventFilterDomain(mustEventFilter(t, withAddress))

		require.NotNil(t, persistence.AnchorSpecification)
		require.NotNil(t, persistence.AnchorSpecification.AddressParameterPosition)
		assert.Equal(t, 0, *persistence.AnchorSpecification.AddressParameterPosition)
	})

	t.Run("AnchorWithoutAddressParameterPosition", func(t *testing.T) {
		persistence := FromEventFilterDomain(mustEventFilter(t, anchor))

		require.NotNil(t, persistence.AnchorSpecification)
		assert.Nil(t, persistence.AnchorSpecification.AddressParameterPosition)
	})

	t.Run("SplNative", func(t *testing.T) {
		address := testAddress
		withAddress, err := solana.NewSplNativeSpecification(solana.SplInstructionMintTo, &address)
		require.NoError(t, err)
		domain := mustEventFilter(t, withAddress)

		persistence := FromEventFilterDomain(domain)

		require.NotNil(t, persistence.SplNativeSpecification)
		assert.Nil(t, persistence.AnchorSpecification)
		assert.Equal(t, solana.SplInstructionMintTo, persistence.SplNativeSpecification.Instruction)
		require.NotNil(t, persistence.SplNativeSpecification.MintAddress)
		assert.Equal(t, testAddress, *persistence.SplNativeSpecification.MintAddress)
		assert.Equal(t, domain.ID(), persistence.SplNativeSpecification.FilterID)
	})
}

func TestToEventFilterDomain_AnchorAddressParameterPosition(t *testing.T) {
	definition, err := solana.NewPublicKeyParameterDefinition(0)
	require.NoError(t, err)
	position := 0
	address := testAddress
	withAddress, err := solana.NewAnchorSpecification(
		solana.AnchorSourceEmitCPI, &address, &position, "Issued", []filter.ParameterDefinition{definition},
	)
	require.NoError(t, err)
	domain := mustEventFilter(t, withAddress)

	roundTripped, err := ToEventFilterDomain(FromEventFilterDomain(domain))

	require.NoError(t, err)
	spec, ok := roundTripped.Specification.(solana.AnchorSpecification)
	require.True(t, ok)
	require.NotNil(t, spec.AccountAddress)
	assert.Equal(t, testAddress, *spec.AccountAddress)
	require.NotNil(t, spec.AddressParameterPosition)
	assert.Equal(t, 0, *spec.AddressParameterPosition)
}

// orderTypeDefinition builds the Dealing program's OrderType:
// Subscription(OnChain(u8,u8) | OffChain) | Redemption(u8,u8).
func orderTypeDefinition(t *testing.T, position int) solana.EnumParameterDefinition {
	t.Helper()
	u8 := func(position int) filter.ParameterDefinition {
		def, err := solana.NewUintParameterDefinition(position, 8)
		require.NoError(t, err)
		return def
	}
	payment, err := solana.NewEnumParameterDefinition(0, [][]filter.ParameterDefinition{{u8(0), u8(1)}, nil})
	require.NoError(t, err)
	orderType, err := solana.NewEnumParameterDefinition(position, [][]filter.ParameterDefinition{{payment}, {u8(0), u8(1)}})
	require.NoError(t, err)
	return orderType
}

func TestEnumParameterDefinition_Persistence(t *testing.T) {
	t.Run("RoundTrip", func(t *testing.T) {
		amount, err := solana.NewUintParameterDefinition(1, 64)
		require.NoError(t, err)
		definitions := []filter.ParameterDefinition{orderTypeDefinition(t, 0), amount}
		anchor, err := solana.NewAnchorSpecification(solana.AnchorSourceEmitCPI, nil, nil, "SubscriptionRequested", definitions)
		require.NoError(t, err)

		roundTripped, err := ToEventFilterDomain(FromEventFilterDomain(mustEventFilter(t, anchor)))

		require.NoError(t, err)
		spec, ok := roundTripped.Specification.(solana.AnchorSpecification)
		require.True(t, ok)
		assert.Equal(t, definitions, spec.Parameters)
	})

	t.Run("RowsShape", func(t *testing.T) {
		row := fromParameterDefinitionDomain(orderTypeDefinition(t, 4))

		assert.Equal(t, "ENUM", row.Type)
		assert.Equal(t, 4, row.Position)
		require.NotNil(t, row.Length)
		assert.Equal(t, 2, *row.Length)
		require.Len(t, row.Fields, 2)
		for index, variant := range row.Fields {
			assert.Equal(t, "ENUM_VARIANT", variant.Type)
			assert.Equal(t, index, variant.Position)
		}
		assert.Equal(t, "ENUM", row.Fields[0].Fields[0].Type)
		assert.Equal(t, 0, *row.Fields[0].Fields[0].Fields[1].Length) // OffChain: no fields
	})

	t.Run("LoadsRowsInAnyOrder", func(t *testing.T) {
		row := fromParameterDefinitionDomain(orderTypeDefinition(t, 0))
		row.Fields[0], row.Fields[1] = row.Fields[1], row.Fields[0]
		redemption := &row.Fields[0]
		redemption.Fields[0], redemption.Fields[1] = redemption.Fields[1], redemption.Fields[0]

		definition, err := toParameterDefinitionDomain(row)

		require.NoError(t, err)
		assert.Equal(t, orderTypeDefinition(t, 0), definition)
	})

	t.Run("PartiallyLoadedTreeIsAnError", func(t *testing.T) {
		row := fromParameterDefinitionDomain(orderTypeDefinition(t, 0))
		// The OnChain variant's fields were not preloaded.
		row.Fields[0].Fields[0].Fields[0].Fields = nil

		_, err := toParameterDefinitionDomain(row)

		assert.ErrorContains(t, err, "loaded 0 child definitions, saved with 2")
	})

	t.Run("MissingVariantIsAnError", func(t *testing.T) {
		row := fromParameterDefinitionDomain(orderTypeDefinition(t, 0))
		row.Fields[1].Position = 5
		length := 2
		row.Length = &length

		_, err := toParameterDefinitionDomain(row)

		assert.ErrorContains(t, err, "expected variant 1")
	})
}
