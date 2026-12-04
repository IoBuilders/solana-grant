package node

import (
	"time"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

type Janitor struct {
	Threshold time.Duration
	Interval  time.Duration
}

func NewJanitor(threshold time.Duration, interval time.Duration) (*Janitor, error) {
	if threshold <= 0 {
		return nil, domainerrors.NewInvalidFieldError(
			"Threshold", "Janitor", "must be > 0",
		)
	}
	if interval <= 0 {
		return nil, domainerrors.NewInvalidFieldError(
			"Interval", "Janitor", "must be > 0",
		)
	}
	return &Janitor{
		Threshold: threshold,
		Interval:  interval,
	}, nil
}
