package event

import (
	"strconv"

	"github.com/google/uuid"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
)

type EvmContractEvent struct {
	nodeID          uuid.UUID
	filterID        uuid.UUID
	parameters      []parameter.ContractEventParameter
	eventName       string
	commitment      common.Commitment
	contractAddress string
	blockhash       string
	blockNumber     uint64
	logIndex        int
}

func NewEvmContractEvent(
	nodeID uuid.UUID,
	filterID uuid.UUID,
	contractAddress, blockhash string,
	blockNumber uint64,
	logIndex int,
	parameters []parameter.ContractEventParameter,
	eventName string,
	commitment common.Commitment,
) (EvmContractEvent, error) {
	if nodeID == uuid.Nil {
		return EvmContractEvent{}, domainerrors.NewEmptyFieldError("NodeID", "EvmContractEvent")
	}
	if filterID == uuid.Nil {
		return EvmContractEvent{}, domainerrors.NewEmptyFieldError("FilterID", "EvmContractEvent")
	}
	if contractAddress == "" {
		return EvmContractEvent{}, domainerrors.NewEmptyFieldError("ContractAddress", "EvmContractEvent")
	}
	if blockhash == "" {
		return EvmContractEvent{}, domainerrors.NewEmptyFieldError("BlockHash", "EvmContractEvent")
	}
	if eventName == "" {
		return EvmContractEvent{}, domainerrors.NewEmptyFieldError("EventName", "EvmContractEvent")
	}
	if !commitment.IsValid() {
		return EvmContractEvent{}, domainerrors.NewInvalidFieldError(
			"Commitment", "EvmContractEvent", "unsupported Commitment "+commitment.String(),
		)
	}
	if parameters == nil {
		parameters = []parameter.ContractEventParameter{}
	}
	return EvmContractEvent{
		nodeID:          nodeID,
		filterID:        filterID,
		parameters:      parameters,
		eventName:       eventName,
		commitment:      commitment,
		contractAddress: contractAddress,
		blockhash:       blockhash,
		blockNumber:     blockNumber,
		logIndex:        logIndex,
	}, nil
}

func (e EvmContractEvent) EventID() uuid.UUID {
	return GenID(e.nodeID, e.blockhash+strconv.Itoa(e.logIndex)+e.eventName)
}

func (e EvmContractEvent) EventType() Type {
	return TypeContract
}

func (e EvmContractEvent) NodeID() uuid.UUID {
	return e.nodeID
}

func (e EvmContractEvent) FilterID() uuid.UUID {
	return e.filterID
}

func (e EvmContractEvent) Parameters() []parameter.ContractEventParameter {
	return e.parameters
}

func (e EvmContractEvent) EventName() string {
	return e.eventName
}

func (e EvmContractEvent) Commitment() common.Commitment {
	return e.commitment
}

func (e EvmContractEvent) ProgramID() string {
	return e.contractAddress
}

func (e EvmContractEvent) Signature() string {
	return e.blockhash
}

func (e EvmContractEvent) Slot() uint64 {
	return e.blockNumber
}

func (e EvmContractEvent) Index() int {
	return e.logIndex
}

var _ ContractEvent = EvmContractEvent{}
