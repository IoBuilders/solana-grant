package eventstorepersistence

import (
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/eventstore"
)

func FromEventConsumerDomain(domain eventstore.EventConsumer) (EventConsumer, error) {
	return EventConsumer{
		ID:           domain.ID,
		Type:         domain.Type,
		Status:       string(domain.Status),
		EventStoreID: domain.EventStore.ID,
		ErrorDetails: domain.ErrorDetails,
	}, nil
}

func ToEventConsumerDomain(persistence EventConsumer) (eventstore.EventConsumer, error) {
	eventStore, err := ToEventStoreDomain(persistence.EventStore, false)
	if err != nil {
		return eventstore.EventConsumer{}, err
	}
	return eventstore.EventConsumer{
		ID:           persistence.ID,
		Type:         persistence.Type,
		Status:       eventstore.Status(persistence.Status),
		EventStore:   eventStore,
		ErrorDetails: persistence.ErrorDetails,
	}, nil
}
