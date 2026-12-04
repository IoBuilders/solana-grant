package event

import (
	"strconv"

	"github.com/google/uuid"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
)

// SolanaContractEvent is the Solana implementation of ContractEvent, matched
// against a filter and carrying the arguments decoded from the emitting
// program's IDL.
type SolanaContractEvent struct {
	nodeID     uuid.UUID
	filterID   uuid.UUID
	parameters []parameter.ContractEventParameter
	eventName  string
	commitment common.Commitment
	programID  string
	signature  string
	slot       uint64
	index      int
}

func NewSolanaContractEvent(
	nodeID uuid.UUID,
	filterID uuid.UUID,
	programID, signature string,
	slot uint64,
	index int,
	parameters []parameter.ContractEventParameter,
	eventName string,
	commitment common.Commitment,
) (SolanaContractEvent, error) {
	if nodeID == uuid.Nil {
		return SolanaContractEvent{}, domainerrors.NewEmptyFieldError("NodeID", "SolanaContractEvent")
	}
	if filterID == uuid.Nil {
		return SolanaContractEvent{}, domainerrors.NewEmptyFieldError("FilterID", "SolanaContractEvent")
	}
	if programID == "" {
		return SolanaContractEvent{}, domainerrors.NewEmptyFieldError("ProgramID", "SolanaContractEvent")
	}
	if signature == "" {
		return SolanaContractEvent{}, domainerrors.NewEmptyFieldError("Signature", "SolanaContractEvent")
	}
	if eventName == "" {
		return SolanaContractEvent{}, domainerrors.NewEmptyFieldError("EventName", "SolanaContractEvent")
	}
	if !commitment.IsValid() {
		return SolanaContractEvent{}, domainerrors.NewInvalidFieldError(
			"Commitment", "SolanaContractEvent", "unsupported Commitment "+commitment.String(),
		)
	}
	if parameters == nil {
		parameters = []parameter.ContractEventParameter{}
	}
	return SolanaContractEvent{
		nodeID:     nodeID,
		filterID:   filterID,
		parameters: parameters,
		eventName:  eventName,
		commitment: commitment,
		programID:  programID,
		signature:  signature,
		slot:       slot,
		index:      index,
	}, nil
}

func (e SolanaContractEvent) EventID() uuid.UUID {
	return GenID(e.nodeID, e.signature+strconv.Itoa(e.index)+e.eventName)
}

func (e SolanaContractEvent) EventType() Type {
	return TypeContract
}

func (e SolanaContractEvent) NodeID() uuid.UUID {
	return e.nodeID
}

func (e SolanaContractEvent) FilterID() uuid.UUID {
	return e.filterID
}

func (e SolanaContractEvent) Parameters() []parameter.ContractEventParameter {
	return e.parameters
}

func (e SolanaContractEvent) EventName() string {
	return e.eventName
}

func (e SolanaContractEvent) Commitment() common.Commitment {
	return e.commitment
}

func (e SolanaContractEvent) ProgramID() string {
	return e.programID
}

func (e SolanaContractEvent) Signature() string {
	return e.signature
}

func (e SolanaContractEvent) Slot() uint64 {
	return e.slot
}

func (e SolanaContractEvent) Index() int {
	return e.index
}

var _ ContractEvent = SolanaContractEvent{}
