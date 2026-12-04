package node

import (
	"time"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

type EventStore struct {
	Interval  time.Duration
	BatchSize int
}

func NewEventStore(interval time.Duration, batchSize int) (*EventStore, error) {
	if interval <= 0 {
		return nil, domainerrors.NewInvalidFieldError(
			"Interval", "EventStore", "must be > 0",
		)
	}
	if batchSize <= 0 {
		return nil, domainerrors.NewInvalidFieldError(
			"BatchSize", "EventStore", "must be > 0",
		)
	}
	return &EventStore{
		Interval:  interval,
		BatchSize: batchSize,
	}, nil
}
