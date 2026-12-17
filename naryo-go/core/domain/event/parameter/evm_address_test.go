//go:build test

package parameter

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

func TestEvmAddressParameter_New(t *testing.T) {
	t.Run("Valid", func(t *testing.T) {
		p, err := NewEvmAddressParameter(0, "0x5aAeb6053F3E94C9b9A09f33669435E7Ef1BeAed")
		assert.NoError(t, err)
		assert.Equal(t, TypeAddress, p.Type())
		assert.Equal(t, 0, p.Position())
		assert.Equal(t, "0x5aAeb6053F3E94C9b9A09f33669435E7Ef1BeAed", p.Value())
	})

	t.Run("NegativePosition", func(t *testing.T) {
		_, err := NewEvmAddressParameter(-1, "0x5aAeb6053F3E94C9b9A09f33669435E7Ef1BeAed")
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})
}
