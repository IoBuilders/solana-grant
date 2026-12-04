//go:build test

package filter

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

func TestNewDynamicTransactionFilter(t *testing.T) {
	name, err := NewName("failed-mints")
	require.NoError(t, err)

	t.Run("Valid", func(t *testing.T) {
		f, err := NewDynamicTransactionFilter(name, IdentifierTypeAddresses, []int{0, 1}, []TransactionStatus{TransactionStatusFailed})
		require.NoError(t, err)
		assert.Equal(t, name, f.Name())
		assert.Equal(t, FilterTypeTransaction, f.Type())
		assert.Equal(t, IdentifierTypeAddresses, f.IdentifierType)
		assert.Equal(t, []int{0, 1}, f.ValuePositions)
		assert.Equal(t, []TransactionStatus{TransactionStatusFailed}, f.Statuses)
	})

	t.Run("DefaultsToAllStatuses", func(t *testing.T) {
		f, err := NewDynamicTransactionFilter(name, IdentifierTypeAddresses, []int{0}, nil)
		require.NoError(t, err)
		assert.Equal(t, AllTransactionStatuses(), f.Statuses)
	})

	t.Run("CopiesValuePositions", func(t *testing.T) {
		positions := []int{0}
		f, err := NewDynamicTransactionFilter(name, IdentifierTypeAddresses, positions, nil)
		require.NoError(t, err)
		positions[0] = 5
		assert.Equal(t, []int{0}, f.ValuePositions)
	})

	t.Run("BlankName", func(t *testing.T) {
		_, err := NewDynamicTransactionFilter(Name(" "), IdentifierTypeAddresses, []int{0}, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("InvalidIdentifierType", func(t *testing.T) {
		_, err := NewDynamicTransactionFilter(name, IdentifierType("NOPE"), []int{0}, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("NonAddressesIdentifierType", func(t *testing.T) {
		for _, identifierType := range []IdentifierType{
			IdentifierTypeHash, IdentifierTypeToAddress, IdentifierTypeFromAddress, IdentifierTypeIdentityID,
		} {
			_, err := NewDynamicTransactionFilter(name, identifierType, []int{0}, nil)
			assert.ErrorIs(t, err, domainerrors.ErrValidation, identifierType.String())
		}
	})

	t.Run("NoValuePositions", func(t *testing.T) {
		_, err := NewDynamicTransactionFilter(name, IdentifierTypeAddresses, nil, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("NegativeValuePosition", func(t *testing.T) {
		_, err := NewDynamicTransactionFilter(name, IdentifierTypeAddresses, []int{-1}, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("InvalidStatus", func(t *testing.T) {
		_, err := NewDynamicTransactionFilter(name, IdentifierTypeAddresses, []int{0}, []TransactionStatus{"CONFIRMED"})
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})
}

func TestDynamicTransactionFilter_MapToFilter(t *testing.T) {
	name, err := NewName("failed-mints")
	require.NoError(t, err)
	parentID := uuid.New()
	nodeID := uuid.New()
	params := addressParameters(t)

	t.Run("ResolvesValuesInPositionOrder", func(t *testing.T) {
		dynamic, err := NewDynamicTransactionFilter(name, IdentifierTypeAddresses, []int{1, 0}, []TransactionStatus{TransactionStatusFailed})
		require.NoError(t, err)

		built, err := dynamic.MapToFilter(parentID, nodeID, params)
		require.NoError(t, err)

		transactionFilter, ok := built.(*TransactionFilter)
		require.True(t, ok)
		expectedID, err := dynamicFilterID(parentID, name, programAddress, mintAddress)
		require.NoError(t, err)
		assert.Equal(t, expectedID, transactionFilter.ID())
		assert.Equal(t, nodeID, transactionFilter.NodeID())
		assert.Equal(t, name, transactionFilter.Name())
		assert.Equal(t, IdentifierTypeAddresses, transactionFilter.IdentifierType)
		assert.Equal(t, []string{programAddress, mintAddress}, transactionFilter.Value)
		assert.Equal(t, []TransactionStatus{TransactionStatusFailed}, transactionFilter.Statuses)
	})

	t.Run("UnresolvablePosition", func(t *testing.T) {
		dynamic, err := NewDynamicTransactionFilter(name, IdentifierTypeAddresses, []int{0, 9}, nil)
		require.NoError(t, err)

		_, err = dynamic.MapToFilter(parentID, nodeID, params)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("NilParentID", func(t *testing.T) {
		dynamic, err := NewDynamicTransactionFilter(name, IdentifierTypeAddresses, []int{0}, nil)
		require.NoError(t, err)

		_, err = dynamic.MapToFilter(uuid.Nil, nodeID, params)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("DeterministicID", func(t *testing.T) {
		dynamic, err := NewDynamicTransactionFilter(name, IdentifierTypeAddresses, []int{0, 1}, nil)
		require.NoError(t, err)

		first, err := dynamic.MapToFilter(parentID, nodeID, params)
		require.NoError(t, err)
		second, err := dynamic.MapToFilter(parentID, nodeID, params)
		require.NoError(t, err)
		assert.Equal(t, first.ID(), second.ID())

		reordered, err := NewDynamicTransactionFilter(name, IdentifierTypeAddresses, []int{1, 0}, nil)
		require.NoError(t, err)
		third, err := reordered.MapToFilter(parentID, nodeID, params)
		require.NoError(t, err)
		assert.NotEqual(t, first.ID(), third.ID())
	})

	t.Run("NilNodeID", func(t *testing.T) {
		dynamic, err := NewDynamicTransactionFilter(name, IdentifierTypeAddresses, []int{0}, nil)
		require.NoError(t, err)

		_, err = dynamic.MapToFilter(parentID, uuid.Nil, params)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})
}
