//go:build test

package node

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

func TestNewEventStore(t *testing.T) {
	t.Run("Valid", func(t *testing.T) {
		eventStore, err := NewEventStore(2*time.Second, 50)

		require.NoError(t, err)
		assert.Equal(t, 2*time.Second, eventStore.Interval)
		assert.Equal(t, 50, eventStore.BatchSize)
	})

	for name, interval := range map[string]time.Duration{"ZeroInterval": 0, "NegativeInterval": -time.Second} {
		t.Run(name, func(t *testing.T) {
			eventStore, err := NewEventStore(interval, 50)

			assert.ErrorIs(t, err, domainerrors.ErrValidation)
			assert.ErrorContains(t, err, "Field Interval of EventStore is invalid: must be > 0")
			assert.Nil(t, eventStore)
		})
	}

	for name, batchSize := range map[string]int{"ZeroBatchSize": 0, "NegativeBatchSize": -1} {
		t.Run(name, func(t *testing.T) {
			eventStore, err := NewEventStore(time.Second, batchSize)

			assert.ErrorIs(t, err, domainerrors.ErrValidation)
			assert.ErrorContains(t, err, "Field BatchSize of EventStore is invalid: must be > 0")
			assert.Nil(t, eventStore)
		})
	}
}
