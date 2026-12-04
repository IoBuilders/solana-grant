package dispatch

import "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"

// EventCodec turns a domain Event into the payload stored in the outbox and
// back, so the domain types don't need to know how they are serialized.
type EventCodec interface {
	// Encode returns the payload of e and the type it must be decoded as. An
	// event the codec doesn't know is an error.
	Encode(e event.Event) (eventType string, payload []byte, err error)

	// Decode rebuilds the event Encode turned into payload under eventType.
	Decode(eventType string, payload []byte) (event.Event, error)
}
