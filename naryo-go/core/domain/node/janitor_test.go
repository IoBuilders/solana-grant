//go:build test

package node

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

func TestNewJanitor(t *testing.T) {
	t.Run("Valid", func(t *testing.T) {
		janitor, err := NewJanitor(5*time.Minute, time.Minute)

		require.NoError(t, err)
		assert.Equal(t, 5*time.Minute, janitor.Threshold)
		assert.Equal(t, time.Minute, janitor.Interval)
	})

	for name, threshold := range map[string]time.Duration{"ZeroThreshold": 0, "NegativeThreshold": -time.Minute} {
		t.Run(name, func(t *testing.T) {
			janitor, err := NewJanitor(threshold, time.Minute)

			assert.ErrorIs(t, err, domainerrors.ErrValidation)
			assert.ErrorContains(t, err, "Field Threshold of Janitor is invalid: must be > 0")
			assert.Nil(t, janitor)
		})
	}

	for name, interval := range map[string]time.Duration{"ZeroInterval": 0, "NegativeInterval": -time.Minute} {
		t.Run(name, func(t *testing.T) {
			janitor, err := NewJanitor(5*time.Minute, interval)

			assert.ErrorIs(t, err, domainerrors.ErrValidation)
			assert.ErrorContains(t, err, "Field Interval of Janitor is invalid: must be > 0")
			assert.Nil(t, janitor)
		})
	}
}
