package event

import (
	"github.com/google/uuid"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
)

// ContractEvent is a protocol-agnostic view of a program/contract event
// matched against a filter, carrying the arguments decoded from the
// emitting program's IDL.
type ContractEvent interface {
	Event
	Parameters() []parameter.ContractEventParameter

	// FilterID identifies the EventFilter whose match produced this event, so
	// consumers can trace an event back to the filter that captured it (e.g.
	// to build the filter's DynamicFilters out of it).
	FilterID() uuid.UUID

	// EventName identifies which program event this is, e.g. an Anchor IDL
	// event name. It is not decoded independently — it is copied in from the
	// EventFilter specification that matched during ingestion.
	EventName() string

	// Commitment is the confirmation level this event was observed at,
	// stamped from the capturing node's configured Commitment.
	Commitment() common.Commitment
}
