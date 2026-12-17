//go:build test

package solana

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
)

func TestNewEnumParameterDefinition(t *testing.T) {
	field0, err := NewUintParameterDefinition(0, 8)
	require.NoError(t, err)
	field1, err := NewUintParameterDefinition(1, 8)
	require.NoError(t, err)

	t.Run("Valid", func(t *testing.T) {
		variants := [][]filter.ParameterDefinition{{field0, field1}, nil}
		def, err := NewEnumParameterDefinition(4, variants)
		assert.NoError(t, err)
		assert.Equal(t, parameter.TypeStruct, def.Type())
		assert.Equal(t, 4, def.Position())
		assert.Equal(t, variants, def.Variants)
	})

	t.Run("OnlyUnitVariants", func(t *testing.T) {
		_, err := NewEnumParameterDefinition(0, [][]filter.ParameterDefinition{nil, {}})
		assert.NoError(t, err)
	})

	t.Run("NegativePosition", func(t *testing.T) {
		_, err := NewEnumParameterDefinition(-1, [][]filter.ParameterDefinition{nil})
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("NoVariants", func(t *testing.T) {
		_, err := NewEnumParameterDefinition(0, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("TooManyVariants", func(t *testing.T) {
		_, err := NewEnumParameterDefinition(0, make([][]filter.ParameterDefinition, maxEnumVariants+1))
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("MaxVariants", func(t *testing.T) {
		_, err := NewEnumParameterDefinition(0, make([][]filter.ParameterDefinition, maxEnumVariants))
		assert.NoError(t, err)
	})

	t.Run("NilField", func(t *testing.T) {
		_, err := NewEnumParameterDefinition(0, [][]filter.ParameterDefinition{{nil}})
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("DuplicateFieldPosition", func(t *testing.T) {
		dup, err := filter.NewBoolParameterDefinition(0)
		require.NoError(t, err)
		_, err = NewEnumParameterDefinition(0, [][]filter.ParameterDefinition{{field0, dup}})
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})
}
