//go:build test

package parameter

import (
	"math/big"
	"testing"

	"github.com/stretchr/testify/assert"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

func TestEvmIntParameter_New(t *testing.T) {
	t.Run("Valid", func(t *testing.T) {
		p, err := NewEvmIntParameter(1, big.NewInt(-42), 256)
		assert.NoError(t, err)
		assert.Equal(t, TypeInt, p.Type())
		assert.Equal(t, 1, p.Position())
		assert.Equal(t, big.NewInt(-42), p.Value())
		assert.Equal(t, 256, p.BitSize)
	})

	t.Run("EveryAbiBitSize", func(t *testing.T) {
		for bitSize := 8; bitSize <= 256; bitSize += 8 {
			_, err := NewEvmIntParameter(0, big.NewInt(1), bitSize)
			assert.NoError(t, err, "int%d", bitSize)
		}
	})

	t.Run("InvalidBitSize", func(t *testing.T) {
		for _, bitSize := range []int{0, -8, 12, 264} {
			_, err := NewEvmIntParameter(1, big.NewInt(42), bitSize)
			assert.ErrorIs(t, err, domainerrors.ErrValidation, "bitSize %d", bitSize)
		}
	})

	t.Run("NilValue", func(t *testing.T) {
		_, err := NewEvmIntParameter(1, nil, 256)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("NegativePosition", func(t *testing.T) {
		_, err := NewEvmIntParameter(-1, big.NewInt(42), 256)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})
}
