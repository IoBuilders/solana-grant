package store

import (
	"context"
	"time"

	"github.com/google/uuid"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
)

// LatestBlockStore persists lastest block event number.
type LatestBlockStore interface {
	EventStore[event.Event]

	Get(ctx context.Context, nodeID uuid.UUID) (uint64, time.Time, error)
	// Advance sets the node's latest slot, never lowering it.
	Advance(ctx context.Context, nodeID uuid.UUID, slot uint64) error
}
