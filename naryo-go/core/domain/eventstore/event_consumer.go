package eventstore

import (
	"fmt"

	"github.com/google/uuid"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

type Status string

const (
	Pending    Status = "PENDING"
	Processing Status = "PROCESSING"
	Succeeded  Status = "SUCCEEDED"
	Failed     Status = "FAILED"
)

var validTypes = map[Status]struct{}{
	Pending:    {},
	Processing: {},
	Succeeded:  {},
	Failed:     {},
}

func (t Status) IsValid() bool {
	_, ok := validTypes[t]
	return ok
}

func (t Status) IsFailed() bool {
	return t == Failed
}

type EventConsumer struct {
	ID           uuid.UUID
	Type         string
	Status       Status
	EventStore   EventStore
	ErrorDetails *string
}

func NewEventConsumer(id uuid.UUID, consumerType string, status string) (EventConsumer, error) {
	if id == uuid.Nil {
		return EventConsumer{}, domainerrors.NewEmptyFieldError("ID", "EventConsumer")
	}

	if consumerType == "" {
		return EventConsumer{}, domainerrors.NewEmptyFieldError("Type", "EventConsumer")
	}

	if !Status(status).IsValid() {
		return EventConsumer{}, domainerrors.NewInvalidFieldError("Type", "EventConsumer", "unsupported status "+status)
	}

	return EventConsumer{
		ID:     id,
		Type:   consumerType,
		Status: Status(status),
	}, nil
}

func (ec *EventConsumer) TransitToPending() error {
	if !ec.Status.IsFailed() {
		return domainerrors.NewInvalidFieldError("Status", "EventConsumer", fmt.Sprintf("unsupported status %s instead of %s", string(ec.Status), string(Failed)))
	}
	ec.Status = Pending
	return nil
}
