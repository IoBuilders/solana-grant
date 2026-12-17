//go:build test

package parameter

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

func TestStructParameter_New(t *testing.T) {
	field, err := NewStringParameter(0, "value")
	assert.NoError(t, err)

	t.Run("Valid", func(t *testing.T) {
		p, err := NewStructParameter(0, []ContractEventParameter{field})
		assert.NoError(t, err)
		assert.Equal(t, TypeStruct, p.Type())
		assert.Equal(t, []ContractEventParameter{field}, p.Value())
	})

	t.Run("EmptyValue", func(t *testing.T) {
		_, err := NewStructParameter(0, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})
}
