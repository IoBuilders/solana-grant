//go:build test

package parameter

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

func TestBytesParameter_New(t *testing.T) {
	t.Run("Valid", func(t *testing.T) {
		p, err := NewBytesParameter(0, []byte{1, 2, 3})
		assert.NoError(t, err)
		assert.Equal(t, TypeBytes, p.Type())
		assert.Equal(t, []byte{1, 2, 3}, p.Value())
	})

	t.Run("NilValue", func(t *testing.T) {
		_, err := NewBytesParameter(0, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})
}
