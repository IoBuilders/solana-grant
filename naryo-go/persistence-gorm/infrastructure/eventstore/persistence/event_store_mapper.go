package eventstorepersistence

import (
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/eventstore"
)

func FromEventStoreDomain(domain eventstore.EventStore) (EventStore, error) {
	eventConsumers := make([]EventConsumer, 0, len(domain.EventConsumers))
	for _, eventConsumer := range domain.EventConsumers {
		eventConsumerPersistence, err := FromEventConsumerDomain(eventConsumer)
		if err != nil {
			return EventStore{}, err
		}
		eventConsumerPersistence.EventStoreID = domain.ID
		eventConsumers = append(eventConsumers, eventConsumerPersistence)
	}
	return EventStore{
		ID:              domain.ID,
		Type:            domain.Type,
		Payload:         domain.Payload,
		EventConsumers:  eventConsumers,
		TraceParent:     domain.TraceParent,
		PublicationType: string(domain.PublicationType),
	}, nil
}

func ToEventStoreDomain(persistence EventStore, includeConsumers bool) (eventstore.EventStore, error) {
	var eventConsumers []eventstore.EventConsumer
	if includeConsumers {
		eventConsumers = make([]eventstore.EventConsumer, 0, len(persistence.EventConsumers))
		for _, eventConsumer := range persistence.EventConsumers {
			eventConsumerDomain, err := ToEventConsumerDomain(eventConsumer)
			if err != nil {
				return eventstore.EventStore{}, err
			}
			eventConsumerDomain.EventStore.ID = persistence.ID
			eventConsumers = append(eventConsumers, eventConsumerDomain)
		}
	}
	return eventstore.EventStore{
		ID:              persistence.ID,
		Type:            persistence.Type,
		Payload:         persistence.Payload,
		EventConsumers:  eventConsumers,
		TraceParent:     persistence.TraceParent,
		PublicationType: eventstore.PublicationType(persistence.PublicationType),
	}, nil
}
