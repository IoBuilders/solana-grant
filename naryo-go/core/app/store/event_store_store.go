package store

import (
	"context"
	"time"

	"github.com/google/uuid"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/eventstore"
)

type EventStoreStore interface {
	Store[eventstore.EventStore]
	Get(ctx context.Context, eventID uuid.UUID) (eventstore.EventStore, error)
	// SaveEventConsumer upserts a single consumer by its ID, writing all of its
	// fields. The consumer's EventStore.ID names the event it belongs to. Unlike
	// Save, it touches no other consumer of the event, so concurrent saves of
	// different consumers never overwrite one another.
	SaveEventConsumer(ctx context.Context, consumer eventstore.EventConsumer) error
	ClaimPendingEvents(ctx context.Context, limit int) ([]eventstore.EventStore, error)
	UpdateStuckEventConsumers(ctx context.Context, cutoff time.Time) (int64, error)
}
