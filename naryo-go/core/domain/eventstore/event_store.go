package eventstore

import (
	"github.com/google/uuid"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

type PublicationType string

const (
	Memory PublicationType = "MEMORY"
)

var validPublicationTypes = map[PublicationType]struct{}{
	Memory: {},
}

func (t PublicationType) IsValid() bool {
	_, ok := validPublicationTypes[t]
	return ok
}

type EventStore struct {
	ID              uuid.UUID
	Type            string
	Payload         []byte
	EventConsumers  []EventConsumer
	TraceParent     string
	PublicationType PublicationType
}

func NewEventStore(id uuid.UUID, eventType string, payload []byte, eventConsumers []EventConsumer, traceParent string, publicationType PublicationType) (EventStore, error) {
	if id == uuid.Nil {
		return EventStore{}, domainerrors.NewEmptyFieldError("ID", "EventStore")
	}
	if eventType == "" {
		return EventStore{}, domainerrors.NewEmptyFieldError("Type", "EventStore")
	}

	if len(payload) == 0 {
		return EventStore{}, domainerrors.NewEmptyFieldError("Payload", "EventStore")
	}

	if !PublicationType(publicationType).IsValid() {
		return EventStore{}, domainerrors.NewInvalidFieldError("PublicationType", "EventStore", "unsupported type "+string(publicationType))
	}

	if eventConsumers != nil {
		for i := range eventConsumers {
			eventConsumers[i].EventStore.ID = id
		}
	}

	return EventStore{
		ID:              id,
		Type:            eventType,
		Payload:         payload,
		EventConsumers:  eventConsumers,
		TraceParent:     traceParent,
		PublicationType: PublicationType(publicationType),
	}, nil
}
