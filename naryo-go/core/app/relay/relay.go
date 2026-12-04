package relay

import (
	"context"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/eventstore"
)

type Relay interface {
	Relay(ctx context.Context, events *[]eventstore.EventStore) error
	// Wait blocks until all in-flight listener goroutines have finished. Call it
	// from the application shutdown hook after the StoreWorker context has been
	// cancelled, so listeners release their DB connections before the process exits.
	Wait()
}
