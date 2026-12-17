//go:build test

package evm

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
)

func TestNewUintParameterDefinition(t *testing.T) {
	t.Run("Valid", func(t *testing.T) {
		def, err := NewUintParameterDefinition(0, 256)
		assert.NoError(t, err)
		assert.Equal(t, parameter.TypeUint, def.Type())
		assert.Equal(t, 0, def.Position())
		assert.Equal(t, 256, def.BitSize)
	})

	t.Run("NegativePosition", func(t *testing.T) {
		_, err := NewUintParameterDefinition(-1, 256)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("ValidBitSizes", func(t *testing.T) {
		for bitSize := 8; bitSize <= 256; bitSize += 8 {
			_, err := NewUintParameterDefinition(0, bitSize)
			assert.NoError(t, err, "bitSize %d", bitSize)
		}
	})

	t.Run("InvalidBitSize", func(t *testing.T) {
		for _, bitSize := range []int{-8, 0, 7, 12, 264} {
			_, err := NewUintParameterDefinition(0, bitSize)
			assert.ErrorIs(t, err, domainerrors.ErrValidation, "bitSize %d", bitSize)
		}
	})
}
