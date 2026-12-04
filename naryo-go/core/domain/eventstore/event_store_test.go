//go:build test

package eventstore

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewEventStore_ConsumersNameTheirEvent(t *testing.T) {
	first, err := NewEventConsumer(uuid.New(), "dispatch.FirstTrigger", string(Pending))
	require.NoError(t, err)
	second, err := NewEventConsumer(uuid.New(), "dispatch.SecondTrigger", string(Succeeded))
	require.NoError(t, err)
	consumers := []EventConsumer{first, second}
	id := uuid.New()

	es, err := NewEventStore(id, "event.SolanaBlockEvent", []byte(`{}`), consumers, "", Memory)

	require.NoError(t, err)
	require.Len(t, es.EventConsumers, 2)
	for i, c := range es.EventConsumers {
		assert.Equal(t, id, c.EventStore.ID)
		assert.Equal(t, consumers[i].ID, c.ID)
		assert.Equal(t, consumers[i].Type, c.Type)
		assert.Equal(t, consumers[i].Status, c.Status)
	}
}

func TestNewEventStore_WithoutConsumers(t *testing.T) {
	es, err := NewEventStore(uuid.New(), "event.SolanaBlockEvent", []byte(`{}`), nil, "", Memory)

	require.NoError(t, err)
	assert.Empty(t, es.EventConsumers)
}
