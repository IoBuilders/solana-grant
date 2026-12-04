package broadcast

import (
	"context"
	"errors"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/broadcaster"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
)

var NonRetryableProducerError = errors.New("non retryable producer error")

// Producer delivers a domain Event to a Broadcaster's target destinations,
// through the transport described by Configuration.
type Producer interface {
	Produce(ctx context.Context, b broadcaster.Broadcaster, configuration broadcaster.Configuration, e event.Event) error
	Supports(t broadcaster.Type) bool
}
