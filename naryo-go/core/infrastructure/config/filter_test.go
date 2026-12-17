//go:build test

package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	domainfilter "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter/evm"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter/solana"
)

const (
	validFilterID     = "00000000-0000-0000-0000-000000000001"
	validFilterNodeID = "00000000-0000-0000-0000-000000000002"
)

func ptr(s string) *string { return &s }

func TestFilterProperties_Map_InvalidID(t *testing.T) {
	fp := &FilterProperties{
		ID:     "not-a-uuid",
		NodeID: validFilterNodeID,
		Type:   domainfilter.FilterTypeTransaction.String(),
	}

	_, err := fp.Map()

	assert.Error(t, err)
}

func TestFilterProperties_Map_InvalidNodeID(t *testing.T) {
	fp := &FilterProperties{
		ID:     validFilterID,
		NodeID: "not-a-uuid",
		Type:   domainfilter.FilterTypeTransaction.String(),
	}

	_, err := fp.Map()

	assert.Error(t, err)
}

func TestFilterProperties_Map_UnsupportedType(t *testing.T) {
	fp := &FilterProperties{
		ID:     validFilterID,
		NodeID: validFilterNodeID,
		Type:   "UNKNOWN",
	}

	_, err := fp.Map()

	assert.ErrorContains(t, err, "unsupported filter type: UNKNOWN")
}

func TestFilterProperties_Map_TransactionFilter_Success(t *testing.T) {
	fp := &FilterProperties{
		ID:             validFilterID,
		NodeID:         validFilterNodeID,
		Name:           "tx-filter",
		Type:           domainfilter.FilterTypeTransaction.String(),
		IdentifierType: string(domainfilter.IdentifierTypeHash),
		Value:          []string{"0xabc123"},
		Statuses:       []string{domainfilter.TransactionStatusFailed.String()},
	}

	result, err := fp.Map()

	require.NoError(t, err)
	require.NotNil(t, result)
	assert.Equal(t, domainfilter.FilterTypeTransaction, result.Type())
	assert.Equal(t, domainfilter.Name("tx-filter"), result.Name())
	tf, ok := result.(*domainfilter.TransactionFilter)
	require.True(t, ok)
	assert.Equal(t, domainfilter.IdentifierTypeHash, tf.IdentifierType)
	assert.Equal(t, []string{"0xabc123"}, tf.Value)
	assert.Equal(t, []domainfilter.TransactionStatus{domainfilter.TransactionStatusFailed}, tf.Statuses)
}

func TestFilterProperties_Map_TransactionFilter_DefaultsToAllStatuses(t *testing.T) {
	fp := &FilterProperties{
		ID:             validFilterID,
		NodeID:         validFilterNodeID,
		Name:           "tx-filter",
		Type:           domainfilter.FilterTypeTransaction.String(),
		IdentifierType: string(domainfilter.IdentifierTypeHash),
		Value:          []string{"0xabc123"},
		// Statuses omitted — Map must default to all statuses
	}

	result, err := fp.Map()

	require.NoError(t, err)
	tf, ok := result.(*domainfilter.TransactionFilter)
	require.True(t, ok)
	assert.Equal(t, domainfilter.AllTransactionStatuses(), tf.Statuses)
}

func TestFilterProperties_Map_TransactionFilter_InvalidStatus(t *testing.T) {
	fp := &FilterProperties{
		ID:             validFilterID,
		NodeID:         validFilterNodeID,
		Name:           "tx-filter",
		Type:           domainfilter.FilterTypeTransaction.String(),
		IdentifierType: string(domainfilter.IdentifierTypeHash),
		Value:          []string{"0xabc123"},
		// CONFIRMED is a commitment level, configured on the node, not a filter status.
		Statuses: []string{"CONFIRMED"},
	}

	_, err := fp.Map()

	assert.ErrorIs(t, err, domainerrors.ErrValidation)
}

func TestFilterProperties_Map_EventFilter_AnchorStrategy_Success(t *testing.T) {
	contractAddr := "TokenkegQfeZyiNwAJbNbGKPFXCWuBvf9Ss623VQ5DA"
	accountAddr := "SomeAccount"
	fp := &FilterProperties{
		ID:              validFilterID,
		NodeID:          validFilterNodeID,
		Name:            "event-filter",
		Type:            domainfilter.FilterTypeEvent.String(),
		Scope:           string(domainfilter.ScopeContract),
		ContractAddress: &contractAddr,
		Specification: FilterSpecificationProperties{
			Strategy:       solana.StrategyAnchor.String(),
			Source:         string(solana.AnchorSourceEmitCPI),
			AccountAddress: &accountAddr,
			Signature:      "SomeEventName()",
		},
	}

	result, err := fp.Map()

	require.NoError(t, err)
	require.NotNil(t, result)
	assert.Equal(t, domainfilter.FilterTypeEvent, result.Type())
	assert.Equal(t, domainfilter.Name("event-filter"), result.Name())
	ef, ok := result.(*domainfilter.EventFilter)
	require.True(t, ok)
	assert.Equal(t, domainfilter.ScopeContract, ef.Scope)
	assert.Equal(t, solana.StrategyAnchor, ef.Specification.Strategy())
}

func TestFilterProperties_Map_EventFilter_AnchorStrategy_Signature(t *testing.T) {
	contractAddr := "TokenkegQfeZyiNwAJbNbGKPFXCWuBvf9Ss623VQ5DA"
	fp := &FilterProperties{
		ID:              validFilterID,
		NodeID:          validFilterNodeID,
		Name:            "event-filter",
		Type:            domainfilter.FilterTypeEvent.String(),
		Scope:           string(domainfilter.ScopeContract),
		ContractAddress: &contractAddr,
		Specification: FilterSpecificationProperties{
			Strategy:       solana.StrategyAnchor.String(),
			Source:         string(solana.AnchorSourceEmitCPI),
			AccountAddress: ptr("SomeAccount"),
			Signature:      "Transfer(uint16,string,bytes)",
		},
	}

	result, err := fp.Map()

	require.NoError(t, err)
	ef, ok := result.(*domainfilter.EventFilter)
	require.True(t, ok)
	spec, ok := ef.Specification.(solana.AnchorSpecification)
	require.True(t, ok)
	assert.Equal(t, "Transfer", spec.EventName())
	require.Len(t, spec.Parameters, 3)
	uintDef, ok := spec.Parameters[0].(solana.UintParameterDefinition)
	require.True(t, ok)
	assert.Equal(t, 16, uintDef.BitSize)
	assert.IsType(t, domainfilter.StringParameterDefinition{}, spec.Parameters[1])
	assert.IsType(t, domainfilter.BytesParameterDefinition{}, spec.Parameters[2])
}

func TestFilterProperties_Map_EventFilter_StatusesRejected(t *testing.T) {
	contractAddr := "TokenkegQfeZyiNwAJbNbGKPFXCWuBvf9Ss623VQ5DA"
	fp := &FilterProperties{
		ID:              validFilterID,
		NodeID:          validFilterNodeID,
		Name:            "event-filter",
		Type:            domainfilter.FilterTypeEvent.String(),
		Scope:           string(domainfilter.ScopeContract),
		ContractAddress: &contractAddr,
		Statuses:        []string{domainfilter.TransactionStatusSuccess.String()},
		Specification: FilterSpecificationProperties{
			Strategy:       solana.StrategyAnchor.String(),
			Source:         string(solana.AnchorSourceEmitCPI),
			AccountAddress: ptr("SomeAccount"),
			Signature:      "Transfer(uint16,string,bytes)",
		},
	}

	_, err := fp.Map()

	assert.ErrorContains(t, err, "statuses is not supported for EVENT filters")
}

func TestFilterProperties_Map_EventFilter_AnchorStrategy_InvalidSignature(t *testing.T) {
	fp := &FilterProperties{
		ID:     validFilterID,
		NodeID: validFilterNodeID,
		Name:   "event-filter",
		Type:   domainfilter.FilterTypeEvent.String(),
		Scope:  string(domainfilter.ScopeGlobal),
		Specification: FilterSpecificationProperties{
			Strategy:       solana.StrategyAnchor.String(),
			Source:         string(solana.AnchorSourceEmitCPI),
			AccountAddress: ptr("SomeAccount"),
			Signature:      "Transfer", // missing "(...)"
		},
	}

	_, err := fp.Map()

	assert.ErrorContains(t, err, "invalid signature")
}

func TestFilterProperties_Map_EventFilter_AnchorStrategy_CompoundParameterTypeAccepted(t *testing.T) {
	fp := &FilterProperties{
		ID:              validFilterID,
		NodeID:          validFilterNodeID,
		Name:            "event-filter",
		Type:            domainfilter.FilterTypeEvent.String(),
		Scope:           string(domainfilter.ScopeContract),
		ContractAddress: ptr("BgVv7zYbf3L4ECwaeNoNqD6unKWvQtgTwRJ2Dma7iSHQ"),
		Specification: FilterSpecificationProperties{
			Strategy:       solana.StrategyAnchor.String(),
			Source:         string(solana.AnchorSourceEmitCPI),
			AccountAddress: ptr("SomeAccount"),
			Signature:      "Transfer(uint16[])",
		},
	}

	result, err := fp.Map()

	require.NoError(t, err)
	ef, ok := result.(*domainfilter.EventFilter)
	require.True(t, ok)
	spec, ok := ef.Specification.(solana.AnchorSpecification)
	require.True(t, ok)
	require.Len(t, spec.Parameters, 1)
	assert.IsType(t, domainfilter.ArrayParameterDefinition{}, spec.Parameters[0])
}

func TestFilterProperties_Map_EventFilter_SplNativeStrategy_Success(t *testing.T) {
	mintAddress := "SomeMint"
	fp := &FilterProperties{
		ID:              validFilterID,
		NodeID:          validFilterNodeID,
		Name:            "event-filter",
		Type:            domainfilter.FilterTypeEvent.String(),
		Scope:           string(domainfilter.ScopeContract),
		ContractAddress: ptr("TokenkegQfeZyiNwAJbNbGKPFXCWuBvf9Ss623VQ5DA"),
		Specification: FilterSpecificationProperties{
			Strategy:    solana.StrategySplNative.String(),
			Instruction: solana.SplInstructionTransfer,
			MintAddress: &mintAddress,
		},
	}

	result, err := fp.Map()

	require.NoError(t, err)
	require.NotNil(t, result)
	assert.Equal(t, domainfilter.FilterTypeEvent, result.Type())
	ef, ok := result.(*domainfilter.EventFilter)
	require.True(t, ok)
	assert.Equal(t, domainfilter.ScopeContract, ef.Scope)
	assert.Equal(t, solana.StrategySplNative, ef.Specification.Strategy())
}

func TestFilterProperties_Map_EventFilter_AnchorStrategy_InvalidSource(t *testing.T) {
	// NewAnchorSpecification rejects an unknown source; the error is propagated
	// through NewEventFilter (nil spec → validation failure).
	fp := &FilterProperties{
		ID:     validFilterID,
		NodeID: validFilterNodeID,
		Name:   "event-filter",
		Type:   domainfilter.FilterTypeEvent.String(),
		Scope:  string(domainfilter.ScopeGlobal),
		Specification: FilterSpecificationProperties{
			Strategy:       solana.StrategyAnchor.String(),
			Source:         "INVALID_SOURCE",
			AccountAddress: ptr("SomeAccount"),
			Signature:      "SomeEventName()",
		},
	}

	_, err := fp.Map()

	assert.Error(t, err)
}

func TestFilterProperties_Map_EventFilter_SplNativeStrategy_UnknownInstruction(t *testing.T) {
	// NewSplNativeSpecification rejects an unknown instruction; the error is
	// propagated through NewEventFilter (nil spec → validation failure).
	mintAddress := "SomeMint"
	fp := &FilterProperties{
		ID:     validFilterID,
		NodeID: validFilterNodeID,
		Name:   "event-filter",
		Type:   domainfilter.FilterTypeEvent.String(),
		Scope:  string(domainfilter.ScopeGlobal),
		Specification: FilterSpecificationProperties{
			Strategy:    solana.StrategySplNative.String(),
			Instruction: "unknownInstruction",
			MintAddress: &mintAddress,
		},
	}

	_, err := fp.Map()

	assert.Error(t, err)
}

func intPtr(i int) *int { return &i }

func validEventFilterProperties(dynamicFilters ...*DynamicFilterProperties) *FilterProperties {
	return &FilterProperties{
		ID:              validFilterID,
		NodeID:          validFilterNodeID,
		Name:            "factory-filter",
		Type:            domainfilter.FilterTypeEvent.String(),
		Scope:           string(domainfilter.ScopeContract),
		ContractAddress: ptr("BgVv7zYbf3L4ECwaeNoNqD6unKWvQtgTwRJ2Dma7iSHQ"),
		Specification: FilterSpecificationProperties{
			Strategy:  solana.StrategyAnchor.String(),
			Source:    string(solana.AnchorSourceEmitCPI),
			Signature: "MintDeployed(pubkey,pubkey)",
		},
		DynamicFilters: dynamicFilters,
	}
}

func TestFilterProperties_Map_EventFilter_DynamicFilters_Success(t *testing.T) {
	fp := validEventFilterProperties(
		&DynamicFilterProperties{
			Name:            "anchor-dynamic",
			Type:            domainfilter.FilterTypeEvent.String(),
			Scope:           string(domainfilter.ScopeContract),
			ContractAddress: ptr("BgVv7zYbf3L4ECwaeNoNqD6unKWvQtgTwRJ2Dma7iSHQ"),
			Specification: DynamicFilterSpecificationProperties{
				Strategy:               solana.StrategyAnchor.String(),
				Source:                 string(solana.AnchorSourceInstruction),
				Signature:              "deactivate(bool)",
				AccountAddressPosition: intPtr(0),
			},
		},
		&DynamicFilterProperties{
			Name:            "spl-dynamic",
			Type:            domainfilter.FilterTypeEvent.String(),
			Scope:           string(domainfilter.ScopeContract),
			ContractAddress: ptr("TokenkegQfeZyiNwAJbNbGKPFXCWuBvf9Ss623VQ5DA"),
			Specification: DynamicFilterSpecificationProperties{
				Strategy:            solana.StrategySplNative.String(),
				Instruction:         solana.SplInstructionMintTo,
				MintAddressPosition: intPtr(1),
			},
		},
		&DynamicFilterProperties{
			Name:           "transaction-dynamic",
			Type:           domainfilter.FilterTypeTransaction.String(),
			IdentifierType: string(domainfilter.IdentifierTypeAddresses),
			ValuePositions: []int{0, 1},
			Statuses:       []string{"FAILED"},
		},
	)

	result, err := fp.Map()

	require.NoError(t, err)
	ef, ok := result.(*domainfilter.EventFilter)
	require.True(t, ok)
	dynamicFilters := ef.DynamicFilters()
	require.Len(t, dynamicFilters, 3)

	anchor, ok := dynamicFilters[0].(*domainfilter.DynamicEventFilter)
	require.True(t, ok)
	assert.Equal(t, domainfilter.Name("anchor-dynamic"), anchor.Name())
	assert.Equal(t, domainfilter.ScopeContract, anchor.Scope)
	require.NotNil(t, anchor.ContractAddress)
	assert.Equal(t, "BgVv7zYbf3L4ECwaeNoNqD6unKWvQtgTwRJ2Dma7iSHQ", *anchor.ContractAddress)
	assert.Equal(t, intPtr(0), anchor.Specification.AddressPosition())
	built, err := anchor.Specification.Build(nil)
	require.NoError(t, err)
	anchorSpec, ok := built.(solana.AnchorSpecification)
	require.True(t, ok)
	assert.Equal(t, solana.AnchorSourceInstruction, anchorSpec.Source)
	assert.Equal(t, "deactivate", anchorSpec.EventName())
	assert.Nil(t, anchorSpec.AccountAddress)
	require.Len(t, anchorSpec.Parameters, 1)

	spl, ok := dynamicFilters[1].(*domainfilter.DynamicEventFilter)
	require.True(t, ok)
	assert.Equal(t, domainfilter.ScopeContract, spl.Scope)
	require.NotNil(t, spl.ContractAddress)
	assert.Equal(t, "TokenkegQfeZyiNwAJbNbGKPFXCWuBvf9Ss623VQ5DA", *spl.ContractAddress)
	assert.Equal(t, intPtr(1), spl.Specification.AddressPosition())
	builtSpl, err := spl.Specification.Build(nil)
	require.NoError(t, err)
	splSpec, ok := builtSpl.(solana.SplNativeSpecification)
	require.True(t, ok)
	assert.Equal(t, solana.SplInstructionMintTo, splSpec.Instruction)
	assert.Nil(t, splSpec.MintAddress)

	transaction, ok := dynamicFilters[2].(*domainfilter.DynamicTransactionFilter)
	require.True(t, ok)
	assert.Equal(t, domainfilter.IdentifierTypeAddresses, transaction.IdentifierType)
	assert.Equal(t, []int{0, 1}, transaction.ValuePositions)
	assert.Equal(t, []domainfilter.TransactionStatus{domainfilter.TransactionStatusFailed}, transaction.Statuses)
}

func TestFilterProperties_Map_EventFilter_DynamicFilters_LiteralContractAddress(t *testing.T) {
	fp := validEventFilterProperties(
		&DynamicFilterProperties{
			Name:            "issued",
			Type:            domainfilter.FilterTypeEvent.String(),
			Scope:           string(domainfilter.ScopeContract),
			ContractAddress: ptr("BgVv7zYbf3L4ECwaeNoNqD6unKWvQtgTwRJ2Dma7iSHQ"),
			Specification: DynamicFilterSpecificationProperties{
				Strategy:                 solana.StrategyAnchor.String(),
				Source:                   string(solana.AnchorSourceEmitCPI),
				Signature:                "Issued(address,address,address,uint64)",
				AccountAddressPosition:   intPtr(2),
				AddressParameterPosition: intPtr(1),
			},
		},
	)

	result, err := fp.Map()

	require.NoError(t, err)
	ef, ok := result.(*domainfilter.EventFilter)
	require.True(t, ok)
	require.Len(t, ef.DynamicFilters(), 1)
	issued, ok := ef.DynamicFilters()[0].(*domainfilter.DynamicEventFilter)
	require.True(t, ok)
	assert.Equal(t, domainfilter.ScopeContract, issued.Scope)
	require.NotNil(t, issued.ContractAddress)
	assert.Equal(t, "BgVv7zYbf3L4ECwaeNoNqD6unKWvQtgTwRJ2Dma7iSHQ", *issued.ContractAddress)

	// accountAddressPosition reads the mint from the parent's event;
	// addressParameterPosition is where Issued itself carries it. They differ
	// here so a mix-up between the two would show.
	assert.Equal(t, intPtr(2), issued.Specification.AddressPosition())
	mint := "74wSaA7WzqZyS3pamibqmF6pMqST1ddskaTDBMQyxbck"
	builtIssued, err := issued.Specification.Build(&mint)
	require.NoError(t, err)
	issuedSpec, ok := builtIssued.(solana.AnchorSpecification)
	require.True(t, ok)
	require.NotNil(t, issuedSpec.AccountAddress)
	assert.Equal(t, mint, *issuedSpec.AccountAddress)
	assert.Equal(t, intPtr(1), issuedSpec.AddressParameterPosition)
}

func TestFilterProperties_Map_EventFilter_AddressParameterPosition_RequiresAnAddress(t *testing.T) {
	t.Run("FixedFilterWithoutAccountAddress", func(t *testing.T) {
		fp := validEventFilterProperties()
		fp.Specification = FilterSpecificationProperties{
			Strategy:                 solana.StrategyAnchor.String(),
			Source:                   string(solana.AnchorSourceEmitCPI),
			Signature:                "Issued(address,address,address,uint64)",
			AddressParameterPosition: intPtr(0),
		}

		_, err := fp.Map()

		assert.ErrorContains(t, err, "requires AccountAddress")
	})

	t.Run("TemplateWithoutAccountAddressPosition", func(t *testing.T) {
		fp := validEventFilterProperties(&DynamicFilterProperties{
			Name:            "issued",
			Type:            domainfilter.FilterTypeEvent.String(),
			Scope:           string(domainfilter.ScopeContract),
			ContractAddress: ptr("BgVv7zYbf3L4ECwaeNoNqD6unKWvQtgTwRJ2Dma7iSHQ"),
			Specification: DynamicFilterSpecificationProperties{
				Strategy:                 solana.StrategyAnchor.String(),
				Source:                   string(solana.AnchorSourceEmitCPI),
				Signature:                "Issued(address,address,address,uint64)",
				AddressParameterPosition: intPtr(0),
			},
		})

		_, err := fp.Map()

		assert.ErrorContains(t, err, "requires AccountAddressPosition")
	})
}

func TestFilterProperties_Map_EventFilter_AddressParameterPosition(t *testing.T) {
	fp := &FilterProperties{
		ID:              validFilterID,
		NodeID:          validFilterNodeID,
		Name:            "issued-of-a-mint",
		Type:            domainfilter.FilterTypeEvent.String(),
		Scope:           string(domainfilter.ScopeContract),
		ContractAddress: ptr("BgVv7zYbf3L4ECwaeNoNqD6unKWvQtgTwRJ2Dma7iSHQ"),
		Specification: FilterSpecificationProperties{
			Strategy:                 solana.StrategyAnchor.String(),
			Source:                   string(solana.AnchorSourceEmitCPI),
			Signature:                "Issued(address,address,address,uint64)",
			AccountAddress:           ptr("74wSaA7WzqZyS3pamibqmF6pMqST1ddskaTDBMQyxbck"),
			AddressParameterPosition: intPtr(0),
		},
	}

	result, err := fp.Map()

	require.NoError(t, err)
	ef, ok := result.(*domainfilter.EventFilter)
	require.True(t, ok)
	spec, ok := ef.Specification.(solana.AnchorSpecification)
	require.True(t, ok)
	require.NotNil(t, spec.AccountAddress)
	assert.Equal(t, "74wSaA7WzqZyS3pamibqmF6pMqST1ddskaTDBMQyxbck", *spec.AccountAddress)
	assert.Equal(t, intPtr(0), spec.AddressParameterPosition)
}

func TestFilterProperties_Map_EventFilter_AddressParameterPosition_Invalid(t *testing.T) {
	t.Run("OnSplNativeSpecification", func(t *testing.T) {
		fp := validEventFilterProperties()
		fp.Specification = FilterSpecificationProperties{
			Strategy:                 solana.StrategySplNative.String(),
			Instruction:              solana.SplInstructionMintTo,
			AddressParameterPosition: intPtr(0),
		}

		_, err := fp.Map()

		assert.ErrorContains(t, err, "addressParameterPosition is not supported for SPL_NATIVE specifications")
	})

	t.Run("OnSplNativeTemplate", func(t *testing.T) {
		fp := validEventFilterProperties(&DynamicFilterProperties{
			Name:  "spl-dynamic",
			Type:  domainfilter.FilterTypeEvent.String(),
			Scope: string(domainfilter.ScopeGlobal),
			Specification: DynamicFilterSpecificationProperties{
				Strategy:                 solana.StrategySplNative.String(),
				Instruction:              solana.SplInstructionMintTo,
				AddressParameterPosition: intPtr(0),
			},
		})

		_, err := fp.Map()

		assert.ErrorContains(t, err, "addressParameterPosition is not supported for SPL_NATIVE specifications")
	})

	t.Run("PositionOfAParameterThatIsNotAnAddress", func(t *testing.T) {
		fp := validEventFilterProperties()
		fp.Specification = FilterSpecificationProperties{
			Strategy:                 solana.StrategyAnchor.String(),
			Source:                   string(solana.AnchorSourceEmitCPI),
			Signature:                "Issued(address,uint64)",
			AccountAddress:           ptr("SomeMint"),
			AddressParameterPosition: intPtr(1),
		}

		_, err := fp.Map()

		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})
}

func TestFilterProperties_Map_EventFilter_NoDynamicFilters(t *testing.T) {
	result, err := validEventFilterProperties().Map()

	require.NoError(t, err)
	ef, ok := result.(*domainfilter.EventFilter)
	require.True(t, ok)
	assert.Empty(t, ef.DynamicFilters())
}

func TestFilterProperties_Map_TransactionFilter_DynamicFiltersRejected(t *testing.T) {
	fp := &FilterProperties{
		ID:             validFilterID,
		NodeID:         validFilterNodeID,
		Name:           "tx-filter",
		Type:           domainfilter.FilterTypeTransaction.String(),
		IdentifierType: string(domainfilter.IdentifierTypeHash),
		Value:          []string{"0xabc"},
		DynamicFilters: []*DynamicFilterProperties{{
			Name:           "transaction-dynamic",
			Type:           domainfilter.FilterTypeTransaction.String(),
			IdentifierType: string(domainfilter.IdentifierTypeAddresses),
			ValuePositions: []int{0},
		}},
	}

	_, err := fp.Map()

	assert.ErrorContains(t, err, "only EVENT filters accept dynamicFilters")
}

func TestFilterProperties_Map_EventFilter_DynamicFilters_Invalid(t *testing.T) {
	tests := []struct {
		name          string
		dynamicFilter *DynamicFilterProperties
		assertErr     func(t *testing.T, err error)
	}{
		{
			name: "StatusesOnEventTemplate",
			dynamicFilter: &DynamicFilterProperties{
				Name:     "event-dynamic",
				Type:     domainfilter.FilterTypeEvent.String(),
				Scope:    string(domainfilter.ScopeGlobal),
				Statuses: []string{"FAILED"},
				Specification: DynamicFilterSpecificationProperties{
					Strategy:    solana.StrategySplNative.String(),
					Instruction: solana.SplInstructionMintTo,
				},
			},
			assertErr: func(t *testing.T, err error) {
				assert.ErrorContains(t, err, "only TRANSACTION dynamic filters accept statuses")
			},
		},
		{
			name:          "UnknownType",
			dynamicFilter: &DynamicFilterProperties{Name: "dynamic", Type: "UNKNOWN"},
			assertErr: func(t *testing.T, err error) {
				assert.ErrorContains(t, err, "unsupported dynamic filter type: UNKNOWN")
			},
		},
		{
			name: "UnknownStrategy",
			dynamicFilter: &DynamicFilterProperties{
				Name:          "event-dynamic",
				Type:          domainfilter.FilterTypeEvent.String(),
				Scope:         string(domainfilter.ScopeGlobal),
				Specification: DynamicFilterSpecificationProperties{Strategy: "UNKNOWN"},
			},
			assertErr: func(t *testing.T, err error) {
				assert.ErrorContains(t, err, "unsupported dynamic filter strategy: UNKNOWN")
			},
		},
		{
			name: "MintAddressPositionOnAnchorTemplate",
			dynamicFilter: &DynamicFilterProperties{
				Name:  "event-dynamic",
				Type:  domainfilter.FilterTypeEvent.String(),
				Scope: string(domainfilter.ScopeGlobal),
				Specification: DynamicFilterSpecificationProperties{
					Strategy:            solana.StrategyAnchor.String(),
					Source:              string(solana.AnchorSourceEmitCPI),
					Signature:           "deactivate()",
					MintAddressPosition: intPtr(0),
				},
			},
			assertErr: func(t *testing.T, err error) {
				assert.ErrorContains(t, err, "mintAddressPosition is not supported for ANCHOR dynamic filters")
			},
		},
		{
			name: "AccountAddressPositionOnSplNativeTemplate",
			dynamicFilter: &DynamicFilterProperties{
				Name:  "event-dynamic",
				Type:  domainfilter.FilterTypeEvent.String(),
				Scope: string(domainfilter.ScopeGlobal),
				Specification: DynamicFilterSpecificationProperties{
					Strategy:               solana.StrategySplNative.String(),
					Instruction:            solana.SplInstructionMintTo,
					AccountAddressPosition: intPtr(0),
				},
			},
			assertErr: func(t *testing.T, err error) {
				assert.ErrorContains(t, err, "accountAddressPosition is not supported for SPL_NATIVE dynamic filters")
			},
		},
		{
			name: "NegativeSpecificationAddressPosition",
			dynamicFilter: &DynamicFilterProperties{
				Name:  "event-dynamic",
				Type:  domainfilter.FilterTypeEvent.String(),
				Scope: string(domainfilter.ScopeGlobal),
				Specification: DynamicFilterSpecificationProperties{
					Strategy:            solana.StrategySplNative.String(),
					Instruction:         solana.SplInstructionMintTo,
					MintAddressPosition: intPtr(-1),
				},
			},
			assertErr: func(t *testing.T, err error) {
				assert.ErrorIs(t, err, domainerrors.ErrValidation)
			},
		},
		{
			name: "ContractScopeTemplateWithoutContractAddress",
			dynamicFilter: &DynamicFilterProperties{
				Name:  "event-dynamic",
				Type:  domainfilter.FilterTypeEvent.String(),
				Scope: string(domainfilter.ScopeContract),
				Specification: DynamicFilterSpecificationProperties{
					Strategy:    solana.StrategySplNative.String(),
					Instruction: solana.SplInstructionMintTo,
				},
			},
			assertErr: func(t *testing.T, err error) {
				assert.ErrorIs(t, err, domainerrors.ErrValidation)
				assert.ErrorContains(t, err, "ContractAddress")
			},
		},
		{
			name: "ContractAddressOnGlobalTemplate",
			dynamicFilter: &DynamicFilterProperties{
				Name:            "event-dynamic",
				Type:            domainfilter.FilterTypeEvent.String(),
				Scope:           string(domainfilter.ScopeGlobal),
				ContractAddress: ptr("SomeProgram"),
				Specification: DynamicFilterSpecificationProperties{
					Strategy:  evm.StrategySolidity.String(),
					Signature: "Transfer(address,address,uint256)",
				},
			},
			assertErr: func(t *testing.T, err error) {
				assert.ErrorIs(t, err, domainerrors.ErrValidation)
			},
		},
		{
			name: "LiteralAccountAddressOnTemplate",
			dynamicFilter: &DynamicFilterProperties{
				Name:  "event-dynamic",
				Type:  domainfilter.FilterTypeEvent.String(),
				Scope: string(domainfilter.ScopeGlobal),
				Specification: DynamicFilterSpecificationProperties{
					Strategy:       solana.StrategyAnchor.String(),
					Source:         string(solana.AnchorSourceEmitCPI),
					Signature:      "deactivate()",
					AccountAddress: ptr("SomeAccount"),
				},
			},
			assertErr: func(t *testing.T, err error) {
				assert.ErrorContains(t, err, "accountAddress/mintAddress is not supported for dynamic filters")
			},
		},
		{
			name: "LiteralMintAddressOnTemplate",
			dynamicFilter: &DynamicFilterProperties{
				Name:  "event-dynamic",
				Type:  domainfilter.FilterTypeEvent.String(),
				Scope: string(domainfilter.ScopeGlobal),
				Specification: DynamicFilterSpecificationProperties{
					Strategy:    solana.StrategySplNative.String(),
					Instruction: solana.SplInstructionMintTo,
					MintAddress: ptr("SomeMint"),
				},
			},
			assertErr: func(t *testing.T, err error) {
				assert.ErrorContains(t, err, "accountAddress/mintAddress is not supported for dynamic filters")
			},
		},
		{
			name:          "NilEntry",
			dynamicFilter: nil,
			assertErr: func(t *testing.T, err error) {
				assert.ErrorContains(t, err, "dynamicFilters entry 0 is empty")
			},
		},
		{
			name: "TransactionTemplateWithHashIdentifier",
			dynamicFilter: &DynamicFilterProperties{
				Name:           "transaction-dynamic",
				Type:           domainfilter.FilterTypeTransaction.String(),
				IdentifierType: string(domainfilter.IdentifierTypeHash),
				ValuePositions: []int{0},
			},
			assertErr: func(t *testing.T, err error) {
				assert.ErrorIs(t, err, domainerrors.ErrValidation)
			},
		},
		{
			name: "InvalidSignature",
			dynamicFilter: &DynamicFilterProperties{
				Name:  "event-dynamic",
				Type:  domainfilter.FilterTypeEvent.String(),
				Scope: string(domainfilter.ScopeGlobal),
				Specification: DynamicFilterSpecificationProperties{
					Strategy:  solana.StrategyAnchor.String(),
					Source:    string(solana.AnchorSourceEmitCPI),
					Signature: "not a signature",
				},
			},
			assertErr: func(t *testing.T, err error) {
				assert.Error(t, err)
			},
		},
		{
			name: "ContractScopeWithoutPosition",
			dynamicFilter: &DynamicFilterProperties{
				Name:  "event-dynamic",
				Type:  domainfilter.FilterTypeEvent.String(),
				Scope: string(domainfilter.ScopeContract),
				Specification: DynamicFilterSpecificationProperties{
					Strategy:            solana.StrategySplNative.String(),
					Instruction:         solana.SplInstructionMintTo,
					MintAddressPosition: intPtr(3),
				},
			},
			assertErr: func(t *testing.T, err error) {
				assert.ErrorIs(t, err, domainerrors.ErrValidation)
			},
		},
		{
			name: "TransactionTemplateWithoutValuePositions",
			dynamicFilter: &DynamicFilterProperties{
				Name:           "transaction-dynamic",
				Type:           domainfilter.FilterTypeTransaction.String(),
				IdentifierType: string(domainfilter.IdentifierTypeAddresses),
			},
			assertErr: func(t *testing.T, err error) {
				assert.ErrorIs(t, err, domainerrors.ErrValidation)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := validEventFilterProperties(tt.dynamicFilter).Map()

			tt.assertErr(t, err)
		})
	}
}

func TestFilterProperties_Map_EventFilter_SolidityStrategy_Success(t *testing.T) {
	contractAddress := "0x5aAeb6053F3E94C9b9A09f33669435E7Ef1BeAed"
	fp := &FilterProperties{
		ID:              validFilterID,
		NodeID:          validFilterNodeID,
		Name:            "transfers",
		Type:            domainfilter.FilterTypeEvent.String(),
		Scope:           string(domainfilter.ScopeContract),
		ContractAddress: &contractAddress,
		Specification: FilterSpecificationProperties{
			Strategy:  evm.StrategySolidity.String(),
			Signature: "Transfer(address,address,uint256)",
		},
	}

	result, err := fp.Map()

	require.NoError(t, err)
	ef, ok := result.(*domainfilter.EventFilter)
	require.True(t, ok)
	require.NotNil(t, ef.ContractAddress)
	assert.Equal(t, contractAddress, *ef.ContractAddress)
	spec, ok := ef.Specification.(evm.SoliditySpecification)
	require.True(t, ok)
	assert.Equal(t, "Transfer", spec.EventName())
	require.Len(t, spec.Parameters, 3)
	assert.IsType(t, evm.AddressParameterDefinition{}, spec.Parameters[0])
	assert.IsType(t, evm.UintParameterDefinition{}, spec.Parameters[2])
}

func TestFilterProperties_Map_EventFilter_SolidityStrategy_Invalid(t *testing.T) {
	tests := map[string]struct {
		specification FilterSpecificationProperties
		wantErr       string
	}{
		"InvalidSignature": {
			specification: FilterSpecificationProperties{Signature: "Transfer(pubkey)"},
			wantErr:       `unsupported parameter type "pubkey"`,
		},
		"Source": {
			specification: FilterSpecificationProperties{Signature: "Transfer()", Source: string(solana.AnchorSourceEmitCPI)},
			wantErr:       "source is not supported for SOLIDITY specifications",
		},
		"Instruction": {
			specification: FilterSpecificationProperties{Signature: "Transfer()", Instruction: solana.SplInstructionMintTo},
			wantErr:       "instruction is not supported for SOLIDITY specifications",
		},
		"MintAddress": {
			specification: FilterSpecificationProperties{Signature: "Transfer()", MintAddress: ptr("SomeMint")},
			wantErr:       "mintAddress is not supported for SOLIDITY specifications",
		},
		"AccountAddress": {
			specification: FilterSpecificationProperties{Signature: "Transfer()", AccountAddress: ptr("SomeAccount")},
			wantErr:       "accountAddress is not supported for SOLIDITY specifications: use the filter's contractAddress",
		},
		"AddressParameterPosition": {
			specification: FilterSpecificationProperties{Signature: "Transfer(address)", AddressParameterPosition: intPtr(0)},
			wantErr:       "addressParameterPosition is not supported for SOLIDITY specifications",
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			fp := validEventFilterProperties()
			fp.Specification = tc.specification
			fp.Specification.Strategy = evm.StrategySolidity.String()

			_, err := fp.Map()

			assert.ErrorContains(t, err, tc.wantErr)
		})
	}
}

func TestFilterProperties_Map_EventFilter_DynamicFilters_Solidity(t *testing.T) {
	t.Run("ContractAddressPosition", func(t *testing.T) {
		fp := validEventFilterProperties(&DynamicFilterProperties{
			Name:                    "token-transfers",
			Type:                    domainfilter.FilterTypeEvent.String(),
			Scope:                   string(domainfilter.ScopeContract),
			ContractAddressPosition: intPtr(1),
			Specification: DynamicFilterSpecificationProperties{
				Strategy:  evm.StrategySolidity.String(),
				Signature: "Transfer(address,address,uint256)",
			},
		})

		result, err := fp.Map()

		require.NoError(t, err)
		ef, ok := result.(*domainfilter.EventFilter)
		require.True(t, ok)
		require.Len(t, ef.DynamicFilters(), 1)
		template, ok := ef.DynamicFilters()[0].(*domainfilter.DynamicEventFilter)
		require.True(t, ok)
		assert.Nil(t, template.ContractAddress)
		assert.Equal(t, intPtr(1), template.ContractAddressPosition)
		assert.Nil(t, template.Specification.AddressPosition())
		built, err := template.Specification.Build(nil)
		require.NoError(t, err)
		spec, ok := built.(evm.SoliditySpecification)
		require.True(t, ok)
		assert.Equal(t, "Transfer", spec.EventName())
		require.Len(t, spec.Parameters, 3)
	})

	invalid := map[string]struct {
		dynamicFilter *DynamicFilterProperties
		assertErr     func(t *testing.T, err error)
	}{
		"ContractAddressAndContractAddressPosition": {
			dynamicFilter: &DynamicFilterProperties{
				Name:                    "token-transfers",
				Type:                    domainfilter.FilterTypeEvent.String(),
				Scope:                   string(domainfilter.ScopeContract),
				ContractAddress:         ptr("0x5aAeb6053F3E94C9b9A09f33669435E7Ef1BeAed"),
				ContractAddressPosition: intPtr(1),
				Specification: DynamicFilterSpecificationProperties{
					Strategy:  evm.StrategySolidity.String(),
					Signature: "Transfer(address,address,uint256)",
				},
			},
			assertErr: func(t *testing.T, err error) {
				assert.ErrorIs(t, err, domainerrors.ErrValidation)
			},
		},
		"ContractAddressPositionOnGlobalTemplate": {
			dynamicFilter: &DynamicFilterProperties{
				Name:                    "token-transfers",
				Type:                    domainfilter.FilterTypeEvent.String(),
				Scope:                   string(domainfilter.ScopeGlobal),
				ContractAddressPosition: intPtr(1),
				Specification: DynamicFilterSpecificationProperties{
					Strategy:  evm.StrategySolidity.String(),
					Signature: "Transfer(address,address,uint256)",
				},
			},
			assertErr: func(t *testing.T, err error) {
				assert.ErrorIs(t, err, domainerrors.ErrValidation)
			},
		},
		"AccountAddressPosition": {
			dynamicFilter: &DynamicFilterProperties{
				Name:                    "token-transfers",
				Type:                    domainfilter.FilterTypeEvent.String(),
				Scope:                   string(domainfilter.ScopeContract),
				ContractAddressPosition: intPtr(1),
				Specification: DynamicFilterSpecificationProperties{
					Strategy:               evm.StrategySolidity.String(),
					Signature:              "Transfer(address,address,uint256)",
					AccountAddressPosition: intPtr(0),
				},
			},
			assertErr: func(t *testing.T, err error) {
				assert.ErrorContains(t, err,
					"accountAddressPosition is not supported for SOLIDITY specifications: use the dynamic filter's contractAddressPosition")
			},
		},
		"InvalidSignature": {
			dynamicFilter: &DynamicFilterProperties{
				Name:                    "token-transfers",
				Type:                    domainfilter.FilterTypeEvent.String(),
				Scope:                   string(domainfilter.ScopeContract),
				ContractAddressPosition: intPtr(1),
				Specification: DynamicFilterSpecificationProperties{
					Strategy:  evm.StrategySolidity.String(),
					Signature: "Transfer(address,option<string>)",
				},
			},
			assertErr: func(t *testing.T, err error) {
				assert.ErrorContains(t, err, `unsupported parameter type "option<string>"`)
			},
		},
	}
	for name, tc := range invalid {
		t.Run(name, func(t *testing.T) {
			_, err := validEventFilterProperties(tc.dynamicFilter).Map()

			tc.assertErr(t, err)
		})
	}
}

func TestFilterProperties_Map_EventFilter_GlobalScopeRejectedForSolanaStrategies(t *testing.T) {
	tests := map[string]FilterSpecificationProperties{
		"Anchor": {
			Strategy:  solana.StrategyAnchor.String(),
			Source:    string(solana.AnchorSourceEmitCPI),
			Signature: "MintDeployed(pubkey,pubkey)",
		},
		"SplNative": {
			Strategy:    solana.StrategySplNative.String(),
			Instruction: solana.SplInstructionTransfer,
		},
	}
	for name, specification := range tests {
		t.Run(name, func(t *testing.T) {
			fp := validEventFilterProperties()
			fp.Scope = string(domainfilter.ScopeGlobal)
			fp.ContractAddress = nil
			fp.Specification = specification

			_, err := fp.Map()

			assert.ErrorIs(t, err, domainerrors.ErrValidation)
			assert.ErrorContains(t, err, "GLOBAL scope is not supported")
		})
	}
}

func TestFilterProperties_Map_EventFilter_DynamicFilters_GlobalScopeRejectedForSolanaStrategies(t *testing.T) {
	tests := map[string]DynamicFilterSpecificationProperties{
		"Anchor": {
			Strategy:               solana.StrategyAnchor.String(),
			Source:                 string(solana.AnchorSourceInstruction),
			Signature:              "deactivate(bool)",
			AccountAddressPosition: intPtr(0),
		},
		"SplNative": {
			Strategy:            solana.StrategySplNative.String(),
			Instruction:         solana.SplInstructionMintTo,
			MintAddressPosition: intPtr(1),
		},
	}
	for name, specification := range tests {
		t.Run(name, func(t *testing.T) {
			fp := validEventFilterProperties(&DynamicFilterProperties{
				Name:          "event-dynamic",
				Type:          domainfilter.FilterTypeEvent.String(),
				Scope:         string(domainfilter.ScopeGlobal),
				Specification: specification,
			})

			_, err := fp.Map()

			assert.ErrorIs(t, err, domainerrors.ErrValidation)
			assert.ErrorContains(t, err, "GLOBAL scope is not supported")
		})
	}
}

func TestFilterProperties_Map_EventFilter_SolidityStrategy_GlobalScopeAccepted(t *testing.T) {
	fp := &FilterProperties{
		ID:     validFilterID,
		NodeID: validFilterNodeID,
		Name:   "transfers",
		Type:   domainfilter.FilterTypeEvent.String(),
		Scope:  string(domainfilter.ScopeGlobal),
		Specification: FilterSpecificationProperties{
			Strategy:  evm.StrategySolidity.String(),
			Signature: "Transfer(address,address,uint256)",
		},
	}

	result, err := fp.Map()

	require.NoError(t, err)
	ef, ok := result.(*domainfilter.EventFilter)
	require.True(t, ok)
	assert.Equal(t, domainfilter.ScopeGlobal, ef.Scope)
	assert.Nil(t, ef.ContractAddress)
	assert.Equal(t, evm.StrategySolidity, ef.Specification.Strategy())
}

func TestFilterProperties_Map_EventFilter_DynamicFilters_Solidity_GlobalScopeAccepted(t *testing.T) {
	fp := validEventFilterProperties(&DynamicFilterProperties{
		Name:  "token-transfers",
		Type:  domainfilter.FilterTypeEvent.String(),
		Scope: string(domainfilter.ScopeGlobal),
		Specification: DynamicFilterSpecificationProperties{
			Strategy:  evm.StrategySolidity.String(),
			Signature: "Transfer(address,address,uint256)",
		},
	})

	result, err := fp.Map()

	require.NoError(t, err)
	ef, ok := result.(*domainfilter.EventFilter)
	require.True(t, ok)
	require.Len(t, ef.DynamicFilters(), 1)
	template, ok := ef.DynamicFilters()[0].(*domainfilter.DynamicEventFilter)
	require.True(t, ok)
	assert.Equal(t, domainfilter.ScopeGlobal, template.Scope)
	assert.Nil(t, template.ContractAddress)
	assert.Nil(t, template.ContractAddressPosition)
}
