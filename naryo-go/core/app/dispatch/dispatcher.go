package dispatch

import (
	"context"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/trigger"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
)

// Dispatcher fans a domain Event out to every registered Trigger.
type Dispatcher interface {
	// Dispatch invokes every registered Trigger that supports e, isolating the
	// failure of any single Trigger, and removes expired disposable triggers
	// before it returns.
	Dispatch(ctx context.Context, e event.Event) error

	// AddTrigger registers a Trigger. Permanent triggers are added at node
	// initialization; disposable triggers may be added at runtime.
	AddTrigger(t trigger.Trigger)

	// EventTriggers returns a map of triggers for the given event. The key of the map is the name of the trigger
	EventTriggers(e event.Event) map[string]trigger.Trigger

	// DecodeEvent rebuilds an event Dispatch stored, from the type and payload
	// it was stored with.
	DecodeEvent(eventType string, payload []byte) (event.Event, error)
}
