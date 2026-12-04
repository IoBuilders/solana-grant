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

const testAddress = "So11111111111111111111111111111111111111112"

func mustEventFilter(t *testing.T, specification filter.Specification) filter.EventFilter {
	t.Helper()
	f, err := filter.NewEventFilter(uuid.New(), filter.Name("event-filter"), uuid.New(), filter.ScopeGlobal, nil, specification, nil, nil)
	require.NoError(t, err)
	return *f
}

func TestFromEventFilterDomain(t *testing.T) {
	definition, err := solana.NewPublicKeyParameterDefinition(0)
	require.NoError(t, err)
	anchor, err := solana.NewAnchorSpecification(solana.AnchorSourceEmitCPI, nil, nil, "MintDeployed", []solana.ParameterDefinition{definition})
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
			solana.AnchorSourceEmitCPI, &address, nil, "MintDeployed", []solana.ParameterDefinition{definition},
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
			solana.AnchorSourceEmitCPI, &address, &position, "Issued", []solana.ParameterDefinition{definition},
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
		solana.AnchorSourceEmitCPI, &address, &position, "Issued", []solana.ParameterDefinition{definition},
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
