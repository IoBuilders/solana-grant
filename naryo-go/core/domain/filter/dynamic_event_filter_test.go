//go:build test

package filter

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

// stubTemplate is a minimal DynamicSpecification: it reads its address at
// position and builds a stubSpecification carrying it. noGlobalScope makes it
// reject GLOBAL scope.
type stubTemplate struct {
	position      *int
	noGlobalScope bool
}

func (stubTemplate) Strategy() Strategy { return Strategy("STUB") }

func (s stubTemplate) SupportsGlobalScope() bool { return !s.noGlobalScope }

func (s stubTemplate) AddressPosition() *int { return s.position }

func (stubTemplate) Build(address *string) (Specification, error) {
	if address == nil {
		return stubSpecification{}, nil
	}
	return stubSpecification{address: *address}, nil
}

// failingBuildTemplate is a DynamicSpecification stub whose Build fails with err.
type failingBuildTemplate struct {
	stubTemplate
	err error
}

func (s failingBuildTemplate) Build(*string) (Specification, error) {
	return nil, s.err
}

func TestNewDynamicEventFilter(t *testing.T) {
	name, err := NewName("mints")
	require.NoError(t, err)

	t.Run("ValidContractScope", func(t *testing.T) {
		address := programAddress
		f, err := NewDynamicEventFilter(name, ScopeContract, &address, nil, stubTemplate{position: intPtr(0)})
		require.NoError(t, err)
		assert.Equal(t, name, f.Name())
		assert.Equal(t, FilterTypeEvent, f.Type())
		assert.Equal(t, ScopeContract, f.Scope)
		require.NotNil(t, f.ContractAddress)
		assert.Equal(t, programAddress, *f.ContractAddress)
		assert.Equal(t, stubTemplate{position: intPtr(0)}, f.Specification)
		assert.Equal(t, intPtr(0), f.Specification.AddressPosition())
	})

	t.Run("ValidGlobalScope", func(t *testing.T) {
		f, err := NewDynamicEventFilter(name, ScopeGlobal, nil, nil, stubTemplate{position: nil})
		require.NoError(t, err)
		assert.Nil(t, f.ContractAddress)
		assert.Nil(t, f.Specification.AddressPosition())
	})

	t.Run("BlankName", func(t *testing.T) {
		_, err := NewDynamicEventFilter(Name("  "), ScopeGlobal, nil, nil, stubTemplate{position: nil})
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("InvalidScope", func(t *testing.T) {
		_, err := NewDynamicEventFilter(name, Scope("PROGRAM"), nil, nil, stubTemplate{position: nil})
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("NilSpecification", func(t *testing.T) {
		_, err := NewDynamicEventFilter(name, ScopeGlobal, nil, nil, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("ContractScopeWithoutAddress", func(t *testing.T) {
		_, err := NewDynamicEventFilter(name, ScopeContract, nil, nil, stubTemplate{position: nil})
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("ContractScopeWithBlankAddress", func(t *testing.T) {
		address := "  "
		_, err := NewDynamicEventFilter(name, ScopeContract, &address, nil, stubTemplate{position: nil})
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("GlobalScopeWithAddress", func(t *testing.T) {
		address := programAddress
		_, err := NewDynamicEventFilter(name, ScopeGlobal, &address, nil, stubTemplate{position: nil})
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("ValidContractScopeWithContractAddressPosition", func(t *testing.T) {
		f, err := NewDynamicEventFilter(name, ScopeContract, nil, intPtr(4), stubTemplate{position: nil})
		require.NoError(t, err)
		assert.Nil(t, f.ContractAddress)
		assert.Equal(t, intPtr(4), f.ContractAddressPosition)
	})

	t.Run("ContractScopeWithAddressAndContractAddressPosition", func(t *testing.T) {
		address := programAddress
		_, err := NewDynamicEventFilter(name, ScopeContract, &address, intPtr(4), stubTemplate{position: nil})
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("NegativeContractAddressPosition", func(t *testing.T) {
		_, err := NewDynamicEventFilter(name, ScopeContract, nil, intPtr(-1), stubTemplate{position: nil})
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("GlobalScopeUnsupportedBySpecification", func(t *testing.T) {
		_, err := NewDynamicEventFilter(name, ScopeGlobal, nil, nil, stubTemplate{noGlobalScope: true})
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("ContractScopeUnaffectedBySpecificationGlobalSupport", func(t *testing.T) {
		address := programAddress
		_, err := NewDynamicEventFilter(name, ScopeContract, &address, nil, stubTemplate{noGlobalScope: true})
		assert.NoError(t, err)
	})

	t.Run("GlobalScopeWithContractAddressPosition", func(t *testing.T) {
		_, err := NewDynamicEventFilter(name, ScopeGlobal, nil, intPtr(4), stubTemplate{position: nil})
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

}

func TestDynamicEventFilter_MapToFilter(t *testing.T) {
	name, err := NewName("mints")
	require.NoError(t, err)
	parentID := uuid.New()
	nodeID := uuid.New()
	params := addressParameters(t)

	t.Run("ContractScopeWithLiteralAddress", func(t *testing.T) {
		address := programAddress
		dynamic, err := NewDynamicEventFilter(name, ScopeContract, &address, nil, stubTemplate{position: intPtr(0)})
		require.NoError(t, err)

		built, err := dynamic.MapToFilter(parentID, nodeID, params)
		require.NoError(t, err)

		eventFilter, ok := built.(*EventFilter)
		require.True(t, ok)
		expectedID, err := dynamicFilterID(parentID, name, programAddress, mintAddress)
		require.NoError(t, err)
		assert.Equal(t, expectedID, eventFilter.ID())
		assert.Equal(t, ScopeContract, eventFilter.Scope)
		require.NotNil(t, eventFilter.ContractAddress)
		assert.Equal(t, programAddress, *eventFilter.ContractAddress)
		assert.Equal(t, stubSpecification{address: mintAddress}, eventFilter.Specification)
	})

	t.Run("ContractScopeWithContractAddressPosition", func(t *testing.T) {
		dynamic, err := NewDynamicEventFilter(name, ScopeContract, nil, intPtr(4), stubTemplate{position: nil})
		require.NoError(t, err)

		built, err := dynamic.MapToFilter(parentID, nodeID, params)
		require.NoError(t, err)

		eventFilter, ok := built.(*EventFilter)
		require.True(t, ok)
		expectedID, err := dynamicFilterID(parentID, name, evmAddress, "")
		require.NoError(t, err)
		assert.Equal(t, expectedID, eventFilter.ID())
		assert.Equal(t, ScopeContract, eventFilter.Scope)
		require.NotNil(t, eventFilter.ContractAddress)
		assert.Equal(t, evmAddress, *eventFilter.ContractAddress)
		assert.Equal(t, stubSpecification{}, eventFilter.Specification)
	})

	t.Run("UnresolvableContractAddress", func(t *testing.T) {
		dynamic, err := NewDynamicEventFilter(name, ScopeContract, nil, intPtr(9), stubTemplate{position: nil})
		require.NoError(t, err)

		_, err = dynamic.MapToFilter(parentID, nodeID, params)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("LiteralAddressNeedsNoParameters", func(t *testing.T) {
		address := programAddress
		dynamic, err := NewDynamicEventFilter(name, ScopeContract, &address, nil, stubTemplate{position: nil})
		require.NoError(t, err)

		built, err := dynamic.MapToFilter(parentID, nodeID, nil)
		require.NoError(t, err)

		eventFilter, ok := built.(*EventFilter)
		require.True(t, ok)
		require.NotNil(t, eventFilter.ContractAddress)
		assert.Equal(t, programAddress, *eventFilter.ContractAddress)
	})

	t.Run("LiteralAddressIsNotSharedWithTheBuiltFilter", func(t *testing.T) {
		address := programAddress
		dynamic, err := NewDynamicEventFilter(name, ScopeContract, &address, nil, stubTemplate{position: nil})
		require.NoError(t, err)

		built, err := dynamic.MapToFilter(parentID, nodeID, nil)
		require.NoError(t, err)
		*built.(*EventFilter).ContractAddress = mintAddress

		assert.Equal(t, programAddress, *dynamic.ContractAddress)
	})

	t.Run("GlobalScopeWithoutSpecificationAddress", func(t *testing.T) {
		dynamic, err := NewDynamicEventFilter(name, ScopeGlobal, nil, nil, stubTemplate{position: nil})
		require.NoError(t, err)

		built, err := dynamic.MapToFilter(parentID, nodeID, params)
		require.NoError(t, err)

		eventFilter, ok := built.(*EventFilter)
		require.True(t, ok)
		assert.Nil(t, eventFilter.ContractAddress)
		assert.Equal(t, stubSpecification{}, eventFilter.Specification)
	})

	t.Run("UnresolvableSpecificationAddress", func(t *testing.T) {
		dynamic, err := NewDynamicEventFilter(name, ScopeGlobal, nil, nil, stubTemplate{position: intPtr(9)})
		require.NoError(t, err)

		_, err = dynamic.MapToFilter(parentID, nodeID, params)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("SpecificationWithAddressError", func(t *testing.T) {
		specErr := errors.New("spec failed")
		spec := failingBuildTemplate{stubTemplate: stubTemplate{position: intPtr(0)}, err: specErr}
		dynamic, err := NewDynamicEventFilter(name, ScopeGlobal, nil, nil, spec)
		require.NoError(t, err)

		_, err = dynamic.MapToFilter(parentID, nodeID, params)
		assert.ErrorIs(t, err, specErr)
	})

	t.Run("NilParentID", func(t *testing.T) {
		dynamic, err := NewDynamicEventFilter(name, ScopeGlobal, nil, nil, stubTemplate{position: nil})
		require.NoError(t, err)

		_, err = dynamic.MapToFilter(uuid.Nil, nodeID, params)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})
}

func TestDynamicEventFilter_MapToFilter_DeterministicID(t *testing.T) {
	name, err := NewName("mints")
	require.NoError(t, err)
	parentID := uuid.New()
	nodeID := uuid.New()
	params := addressParameters(t)
	program, mint := programAddress, mintAddress

	build := func(t *testing.T, parentID uuid.UUID, dynamic *DynamicEventFilter) uuid.UUID {
		t.Helper()
		built, err := dynamic.MapToFilter(parentID, nodeID, params)
		require.NoError(t, err)
		return built.ID()
	}
	template := func(t *testing.T, name Name, scope Scope, contractAddress *string, specificationAddressPosition *int) *DynamicEventFilter {
		t.Helper()
		dynamic, err := NewDynamicEventFilter(name, scope, contractAddress, nil, stubTemplate{position: specificationAddressPosition})
		require.NoError(t, err)
		return dynamic
	}

	t.Run("SameInputsSameID", func(t *testing.T) {
		dynamic := template(t, name, ScopeContract, &program, intPtr(0))
		assert.Equal(t, build(t, parentID, dynamic), build(t, parentID, dynamic))
	})

	t.Run("DifferentParentDifferentID", func(t *testing.T) {
		dynamic := template(t, name, ScopeContract, &program, intPtr(0))
		assert.NotEqual(t, build(t, parentID, dynamic), build(t, uuid.New(), dynamic))
	})

	t.Run("DifferentNameDifferentID", func(t *testing.T) {
		other, err := NewName("other-mints")
		require.NoError(t, err)
		assert.NotEqual(t,
			build(t, parentID, template(t, name, ScopeContract, &program, nil)),
			build(t, parentID, template(t, other, ScopeContract, &program, nil)),
		)
	})

	t.Run("DifferentAddressDifferentID", func(t *testing.T) {
		assert.NotEqual(t,
			build(t, parentID, template(t, name, ScopeContract, &mint, nil)),
			build(t, parentID, template(t, name, ScopeContract, &program, nil)),
		)
	})

	t.Run("ContractAndSpecificationAddressDoNotCollide", func(t *testing.T) {
		assert.NotEqual(t,
			build(t, parentID, template(t, name, ScopeContract, &mint, nil)),
			build(t, parentID, template(t, name, ScopeGlobal, nil, intPtr(0))),
		)
	})

	t.Run("ContractAddressPosition", func(t *testing.T) {
		byPosition := func(t *testing.T, position int) *DynamicEventFilter {
			t.Helper()
			dynamic, err := NewDynamicEventFilter(name, ScopeContract, nil, intPtr(position), stubTemplate{position: nil})
			require.NoError(t, err)
			return dynamic
		}

		assert.NotEqual(t, build(t, parentID, byPosition(t, 0)), build(t, parentID, byPosition(t, 4)),
			"each address read from the event builds its own filter")
		assert.Equal(t, build(t, parentID, template(t, name, ScopeContract, &mint, nil)), build(t, parentID, byPosition(t, 0)),
			"the ID depends on the contract address, not on where it came from")
	})
}
