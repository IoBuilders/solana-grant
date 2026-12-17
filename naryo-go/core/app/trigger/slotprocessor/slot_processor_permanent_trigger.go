package slotprocessor

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/dispatch"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/interactor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/logging"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/trigger"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/block"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
)

// SlotProcessorPermanentTrigger is the PermanentTrigger that, for every
// SlotEvent it processes, asks the BlockInteractor for the block at that
// slot and dispatches the resulting SolanaBlockEvent back into the
// Dispatcher. It ignores every other event.Event.
//
// SlotEvents are expected only for slots that have a block: the poll
// subscriber lists them with BlockInteractor.GetBlocks, so the trigger asks
// for the block straight away, without checking the node's current slot
// first. A slot the leader skipped anyway (block.ErrSlotSkipped) will never
// resolve to a block, so it moves on rather than treating it as a failure. A
// block BlockInteractor reports as not yet available is returned as an error
// wrapping block.ErrBlockNotAvailable. The trigger makes a single attempt per
// slot; retrying is left to its caller.
type SlotProcessorPermanentTrigger struct {
	blockInteractor interactor.BlockInteractor
	dispatcher      dispatch.Dispatcher
}

// NewSlotProcessorPermanentTrigger builds a SlotProcessorPermanentTrigger
// backed by blockInteractor and dispatcher.
func NewSlotProcessorPermanentTrigger(
	blockInteractor interactor.BlockInteractor,
	dispatcher dispatch.Dispatcher,
) *SlotProcessorPermanentTrigger {
	return &SlotProcessorPermanentTrigger{
		blockInteractor: blockInteractor,
		dispatcher:      dispatcher,
	}
}

// Process asks the BlockInteractor for the block at e's slot and dispatches
// the resulting SolanaBlockEvent. Process is only ever called with a
// SlotEvent, since Supports rejects every other event.Event; a returned
// error is logged and isolated by the Dispatcher that called Process.
//
// A skipped slot is not an error: it is logged at debug level and Process
// returns nil without dispatching anything.
func (t *SlotProcessorPermanentTrigger) Process(ctx context.Context, e event.Event) error {
	slotEvent, ok := e.(event.SlotEvent)
	if !ok {
		return nil
	}

	b, err := t.blockInteractor.GetBlock(ctx, slotEvent.Slot())
	// The poll subscriber only dispatches slots that getBlocks lists, so a
	// skipped slot shouldn't normally reach this point. It still can:
	//   - a load-balanced RPC provider may answer getBlocks and getBlock from
	//     different nodes, which don't always agree on the same slot;
	//   - -32009 ("slot skipped, or missing in long-term storage") also maps
	//     to block.ErrSlotSkipped, and a node can return it for an old slot
	//     that did have a block;
	//   - the trigger handles any SlotEvent, not only the poll subscriber's.
	// Such a slot never resolves to a block, so it is not treated as a failure.
	if errors.Is(err, block.ErrSlotSkipped) {
		logging.DebugWithCtx(ctx, "slot processor trigger: slot skipped, no block to dispatch", "slot", slotEvent.Slot())
		return nil
	}
	if err != nil {
		return fmt.Errorf("slot processor trigger: failed to get block for slot %d: %w", slotEvent.Slot(), err)
	}

	solanaBlock, ok := b.(*block.SolanaBlock)
	if !ok || solanaBlock == nil {
		return fmt.Errorf("slot processor trigger: unexpected block type %T for slot %d", b, slotEvent.Slot())
	}

	blockEvent, err := toSolanaBlockEvent(slotEvent.NodeID(), solanaBlock)
	if err != nil {
		return fmt.Errorf("slot processor trigger: failed to build block event for slot %d: %w", slotEvent.Slot(), err)
	}

	return t.dispatcher.Dispatch(ctx, blockEvent)
}

// Supports reports whether e is a SlotEvent.
func (t *SlotProcessorPermanentTrigger) Supports(e event.Event) bool {
	_, ok := e.(event.SlotEvent)
	return ok
}

// toSolanaBlockEvent maps a block.SolanaBlock fetched from a BlockInteractor
// into the SolanaBlockEvent dispatched for it.
func toSolanaBlockEvent(nodeID uuid.UUID, b *block.SolanaBlock) (event.SolanaBlockEvent, error) {
	transactions := make([]event.SolanaTransaction, 0, len(b.Transactions))
	for _, tx := range b.Transactions {
		solanaTx, err := event.NewSolanaTransaction(nodeID, tx.Signature, b.Slot, event.ToInstructionData(tx.Instructions), tx.Accounts, tx.Logs, tx.Err)
		if err != nil {
			return event.SolanaBlockEvent{}, err
		}
		transactions = append(transactions, solanaTx)
	}

	var blockTime *int64
	if b.BlockTime != nil {
		unix := b.BlockTime.Unix()
		blockTime = &unix
	}

	return event.NewSolanaBlockEvent(nodeID, b.Slot, b.Blockhash, blockTime, transactions)
}

var _ trigger.PermanentTrigger = (*SlotProcessorPermanentTrigger)(nil)
