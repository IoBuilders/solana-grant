package event

import "github.com/google/uuid"

// Event is the contract shared by every domain event produced while
// ingesting chain data: it identifies which kind of event it is and which
// Node emitted it.
type Event interface {
	EventID() uuid.UUID
	EventType() Type
	NodeID() uuid.UUID
}

// Generates deterministic uuid based on string
func GenID(nodeID uuid.UUID, s string) uuid.UUID {
	// Use the nodeID as the namespace for the v5 uuid
	return uuid.NewSHA1(nodeID, []byte(s))
}
