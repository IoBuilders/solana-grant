package event

import (
	"strconv"
	"time"

	"github.com/google/uuid"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

// SlotEvent mirrors a Solana slotSubscribe notification.
type SlotEvent struct {
	nodeID uuid.UUID

	slot       uint64
	receivedAt time.Time
}

func NewSlotEvent(nodeID uuid.UUID, slot uint64, receivedAt time.Time) (SlotEvent, error) {
	if nodeID == uuid.Nil {
		return SlotEvent{}, domainerrors.NewEmptyFieldError("NodeID", "SlotEvent")
	}
	return SlotEvent{
		nodeID:     nodeID,
		slot:       slot,
		receivedAt: receivedAt,
	}, nil
}

func (e SlotEvent) EventID() uuid.UUID {
	return GenID(e.nodeID, strconv.FormatUint(e.slot, 10))
}

func (e SlotEvent) EventType() Type {
	return TypeSlot
}

func (e SlotEvent) NodeID() uuid.UUID {
	return e.nodeID
}

func (e SlotEvent) Slot() uint64 {
	return e.slot
}

func (e SlotEvent) ReceivedAt() time.Time {
	return e.receivedAt
}

var _ Event = SlotEvent{}
