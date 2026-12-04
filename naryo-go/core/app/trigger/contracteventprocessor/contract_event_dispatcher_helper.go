package contracteventprocessor

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/dispatch"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
)

// ContractEventDispatcherHelper builds a SolanaContractEvent from decoded
// filter-match data and dispatches it. It exists so that whichever trigger
// eventually decodes a matched transaction (e.g. a future
// SolanaTransactionProcessorPermanentTrigger) does not need to construct and
// dispatch SolanaContractEvent values itself.
type ContractEventDispatcherHelper struct {
	dispatcher dispatch.Dispatcher
}

// NewContractEventDispatcherHelper builds a ContractEventDispatcherHelper
// backed by dispatcher.
func NewContractEventDispatcherHelper(dispatcher dispatch.Dispatcher) *ContractEventDispatcherHelper {
	return &ContractEventDispatcherHelper{dispatcher: dispatcher}
}

// Execute builds a SolanaContractEvent from its constituent decoded data and
// dispatches it. filterID is the EventFilter whose match produced the event.
func (h *ContractEventDispatcherHelper) Execute(
	ctx context.Context,
	nodeID, filterID uuid.UUID,
	programID, signature string,
	slot uint64,
	index int,
	parameters []parameter.ContractEventParameter,
	eventName string,
	commitment common.Commitment,
) error {
	contractEvent, err := event.NewSolanaContractEvent(nodeID, filterID, programID, signature, slot, index, parameters, eventName, commitment)
	if err != nil {
		return fmt.Errorf("contract event dispatcher helper: failed to build contract event: %w", err)
	}

	return h.dispatcher.Dispatch(ctx, contractEvent)
}
