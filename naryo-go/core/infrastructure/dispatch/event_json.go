package eventcodec

import (
	"fmt"
	"time"

	"github.com/google/uuid"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
)

// The JSON names match the Go field names the events were stored with before
// the codec existed, ignoring case (encoding/json matches keys that way), so
// events already in the outbox still decode.

type slotEventJSON struct {
	NodeID     uuid.UUID `json:"nodeId"`
	Slot       uint64    `json:"slot"`
	ReceivedAt time.Time `json:"receivedAt"`
}

func fromSlotEvent(e event.SlotEvent) slotEventJSON {
	return slotEventJSON{NodeID: e.NodeID(), Slot: e.Slot(), ReceivedAt: e.ReceivedAt()}
}

func (j slotEventJSON) toDomain() (event.Event, error) {
	return event.NewSlotEvent(j.NodeID, j.Slot, j.ReceivedAt)
}

type blockEventJSON struct {
	NodeID       uuid.UUID         `json:"nodeId"`
	Slot         uint64            `json:"slot"`
	Blockhash    string            `json:"blockhash"`
	BlockTime    *int64            `json:"blockTime"`
	Transactions []transactionJSON `json:"transactions"`
}

func fromBlockEvent(e event.SolanaBlockEvent) blockEventJSON {
	transactions := make([]transactionJSON, len(e.SolanaTransactions()))
	for i, tx := range e.SolanaTransactions() {
		transactions[i] = fromTransaction(tx)
	}
	return blockEventJSON{
		NodeID:       e.NodeID(),
		Slot:         e.Slot(),
		Blockhash:    e.Blockhash(),
		BlockTime:    e.BlockTime(),
		Transactions: transactions,
	}
}

func (j blockEventJSON) toDomain() (event.Event, error) {
	transactions := make([]event.SolanaTransaction, len(j.Transactions))
	for i, txJSON := range j.Transactions {
		tx, err := txJSON.toDomain()
		if err != nil {
			return nil, fmt.Errorf("transaction %d: %w", i, err)
		}
		transactions[i] = tx
	}
	return event.NewSolanaBlockEvent(j.NodeID, j.Slot, j.Blockhash, j.BlockTime, transactions)
}

// transactionJSON carries a SolanaTransaction: the transaction inside a block
// and both SolanaTransactionEvent and SolanaRawTransactionEvent, which only
// wrap one.
type transactionJSON struct {
	NodeID        uuid.UUID         `json:"nodeId"`
	Signature     string            `json:"signature"`
	Slot          uint64            `json:"slot"`
	Accounts      []string          `json:"accounts"`
	Instructions  []instructionJSON `json:"instructions"`
	Logs          []string          `json:"logs"`
	Err           *string           `json:"err"`
	DecodedReason *string           `json:"decodedReason"`
}

type instructionJSON struct {
	ProgramID string   `json:"programId"`
	Data      []byte   `json:"data"`
	Accounts  []string `json:"accounts"`
	Inner     bool     `json:"inner"`
	Index     int      `json:"index"`
}

func fromTransaction(tx event.SolanaTransaction) transactionJSON {
	instructions := make([]instructionJSON, len(tx.Instructions()))
	for i, instr := range tx.Instructions() {
		instructions[i] = instructionJSON{
			ProgramID: instr.ProgramID,
			Data:      instr.Data,
			Accounts:  instr.Accounts,
			Inner:     instr.Inner,
			Index:     instr.Index,
		}
	}
	return transactionJSON{
		NodeID:        tx.NodeID(),
		Signature:     tx.Signature(),
		Slot:          tx.Slot(),
		Accounts:      tx.Accounts(),
		Instructions:  instructions,
		Logs:          tx.Logs(),
		Err:           tx.Err(),
		DecodedReason: tx.DecodedReason(),
	}
}

func (j transactionJSON) toDomain() (event.SolanaTransaction, error) {
	instructions := make([]event.InstructionData, len(j.Instructions))
	for i, instr := range j.Instructions {
		instructions[i] = event.InstructionData{
			ProgramID: instr.ProgramID,
			Data:      instr.Data,
			Accounts:  instr.Accounts,
			Inner:     instr.Inner,
			Index:     instr.Index,
		}
	}
	tx, err := event.NewSolanaTransaction(j.NodeID, j.Signature, j.Slot, instructions, j.Accounts, j.Logs, j.Err)
	if err != nil {
		return event.SolanaTransaction{}, err
	}
	if j.DecodedReason != nil {
		tx = tx.WithDecodedReason(*j.DecodedReason)
	}
	return tx, nil
}

type contractEventJSON struct {
	NodeID     uuid.UUID       `json:"nodeId"`
	FilterID   uuid.UUID       `json:"filterId"`
	ProgramID  string          `json:"programId"`
	Signature  string          `json:"signature"`
	Slot       uint64          `json:"slot"`
	Index      int             `json:"index"`
	EventName  string          `json:"eventName"`
	Commitment string          `json:"commitment"`
	Parameters []parameterJSON `json:"parameters"`
}

func fromContractEvent(e event.SolanaContractEvent) (contractEventJSON, error) {
	parameters, err := fromParameters(e.Parameters())
	if err != nil {
		return contractEventJSON{}, err
	}
	return contractEventJSON{
		NodeID:     e.NodeID(),
		FilterID:   e.FilterID(),
		ProgramID:  e.ProgramID(),
		Signature:  e.Signature(),
		Slot:       e.Slot(),
		Index:      e.Index(),
		EventName:  e.EventName(),
		Commitment: e.Commitment().String(),
		Parameters: parameters,
	}, nil
}

func (j contractEventJSON) toDomain() (event.Event, error) {
	parameters, err := toParameters(j.Parameters)
	if err != nil {
		return nil, err
	}
	return event.NewSolanaContractEvent(
		j.NodeID,
		j.FilterID,
		j.ProgramID,
		j.Signature,
		j.Slot,
		j.Index,
		parameters,
		j.EventName,
		common.Commitment(j.Commitment),
	)
}
