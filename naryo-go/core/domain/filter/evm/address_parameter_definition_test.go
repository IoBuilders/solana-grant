//go:build test

package evm

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
)

func TestNewAddressParameterDefinition(t *testing.T) {
	t.Run("Valid", func(t *testing.T) {
		def, err := NewAddressParameterDefinition(1)
		assert.NoError(t, err)
		assert.Equal(t, parameter.TypeAddress, def.Type())
		assert.Equal(t, 1, def.Position())
	})

	t.Run("NegativePosition", func(t *testing.T) {
		_, err := NewAddressParameterDefinition(-1)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})
}
