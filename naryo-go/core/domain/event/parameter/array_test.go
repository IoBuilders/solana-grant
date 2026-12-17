//go:build test

package parameter

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

func TestArrayParameter_New(t *testing.T) {
	elem, err := NewBoolParameter(0, true)
	assert.NoError(t, err)

	t.Run("Valid", func(t *testing.T) {
		p, err := NewArrayParameter(0, []ContractEventParameter{elem})
		assert.NoError(t, err)
		assert.Equal(t, TypeArray, p.Type())
		assert.Equal(t, []ContractEventParameter{elem}, p.Value())
	})

	t.Run("NilValue", func(t *testing.T) {
		_, err := NewArrayParameter(0, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("EmptyButNonNilValueIsValid", func(t *testing.T) {
		p, err := NewArrayParameter(0, []ContractEventParameter{})
		assert.NoError(t, err)
		assert.Equal(t, TypeArray, p.Type())
		assert.Empty(t, p.Value())
	})
}
