package event

import (
	"github.com/google/uuid"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/block"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

// SolanaTransaction is a raw transaction as it appears inside a Solana
// block, before any TransactionFilter has matched it. It deliberately does
// not implement TransactionEvent: it is not yet a dispatched/persisted
// event, only the BlockTransaction view BlockEvent.Transactions() exposes.
type SolanaTransaction struct {
	nodeID uuid.UUID

	signature    string
	slot         uint64
	accounts     []string
	instructions []InstructionData
	logs         []string
	err          *string
	// decodedReason is the human-readable reason for a failed transaction,
	// computed by SolanaTransactionProcessorPermanentTrigger via
	// DecodedError before dispatch. It is nil until WithDecodedReason sets
	// it -- NewSolanaTransactionEvent never populates it.
	decodedReason *string
}

// InstructionData is a single instruction within a transaction.
type InstructionData struct {
	ProgramID string
	Data      []byte
	Accounts  []string
	Inner     bool
	Index     int // index inside all transaction instructions. External instructions go first and inner after
}

// toInstructionData maps a SolanaTransaction's raw Instructions into the
// InstructionData carried by the SolanaTransactionEvent built for it.
func ToInstructionData(instructions []block.Instruction) []InstructionData {
	data := make([]InstructionData, len(instructions))
	for i, instr := range instructions {
		data[i] = InstructionData{
			ProgramID: instr.ProgramID,
			Data:      instr.Data,
			Accounts:  instr.Accounts,
			Inner:     instr.Inner,
			Index:     instr.Index,
		}
	}
	return data
}

func NewSolanaTransaction(nodeID uuid.UUID, signature string, slot uint64, instructions []InstructionData, accounts []string, logs []string, err *string) (SolanaTransaction, error) {
	if nodeID == uuid.Nil {
		return SolanaTransaction{}, domainerrors.NewEmptyFieldError("NodeID", "SolanaTransaction")
	}
	if signature == "" {
		return SolanaTransaction{}, domainerrors.NewEmptyFieldError("Signature", "SolanaTransaction")
	}
	if instructions == nil {
		instructions = []InstructionData{}
	}
	if accounts == nil {
		accounts = []string{}
	}
	if logs == nil {
		logs = []string{}
	}
	return SolanaTransaction{
		nodeID:       nodeID,
		signature:    signature,
		slot:         slot,
		accounts:     accounts,
		instructions: instructions,
		logs:         logs,
		err:          err,
	}, nil
}

func (t SolanaTransaction) NodeID() uuid.UUID {
	return t.nodeID
}

func (t SolanaTransaction) Id() string {
	return t.signature
}

func (t SolanaTransaction) Signature() string {
	return t.signature
}

func (t SolanaTransaction) Slot() uint64 {
	return t.slot
}

// Accounts is the transaction message's full account list, as returned by
// the RPC response — distinct from any single InstructionData's Accounts,
// which only lists the accounts that instruction references.
func (t SolanaTransaction) Accounts() []string {
	return t.accounts
}

func (t SolanaTransaction) Instructions() []InstructionData {
	return t.instructions
}

func (t SolanaTransaction) Logs() []string {
	return t.logs
}

// Err is the transaction's error as the node reported it, or nil when the
// transaction succeeded.
func (t SolanaTransaction) Err() *string {
	return t.err
}

// DecodedReason is the human-readable reason for a failed transaction, or
// nil until WithDecodedReason sets it.
func (t SolanaTransaction) DecodedReason() *string {
	return t.decodedReason
}

func (t SolanaTransaction) HasError() bool {
	return t.err != nil
}

// WithDecodedReason returns a copy of t with DecodedReason set to reason.
func (t SolanaTransaction) WithDecodedReason(reason string) SolanaTransaction {
	t.decodedReason = &reason
	return t
}

// ToSolanaTransactionEvent converts t into the SolanaTransactionEvent
// dispatched for it once a TransactionFilter has matched it. t is already
// fully validated, so this conversion cannot fail.
func (t SolanaTransaction) ToSolanaTransactionEvent() SolanaTransactionEvent {
	return SolanaTransactionEvent{SolanaTransaction: t}
}

// Same as for ToSolanaTransactionEvent to covert to SolanaRawTransactionEvent
func (t SolanaTransaction) ToSolanaRawTransactionEvent() SolanaRawTransactionEvent {
	return SolanaRawTransactionEvent{SolanaTransaction: t}
}

var _ BlockTransaction = SolanaTransaction{}

// SolanaTransactionEvent is the Solana implementation of TransactionEvent:
// a SolanaTransaction that has matched an active TransactionFilter and is
// being dispatched/persisted.
type SolanaTransactionEvent struct {
	SolanaTransaction
}

func NewSolanaTransactionEvent(nodeID uuid.UUID, signature string, slot uint64, instructions []InstructionData, accounts []string, logs []string, err *string) (SolanaTransactionEvent, error) {
	tx, txErr := NewSolanaTransaction(nodeID, signature, slot, instructions, accounts, logs, err)
	if txErr != nil {
		return SolanaTransactionEvent{}, txErr
	}
	return tx.ToSolanaTransactionEvent(), nil
}

func (t SolanaTransactionEvent) EventID() uuid.UUID {
	return GenID(t.nodeID, t.EventType().String()+t.signature)
}

func (t SolanaTransactionEvent) EventType() Type {
	return TypeTransaction
}

func (t SolanaTransactionEvent) HasError() bool {
	return t.err != nil
}

// WithDecodedReason returns a copy of t with DecodedReason set to reason.
func (t SolanaTransactionEvent) WithDecodedReason(reason string) SolanaTransactionEvent {
	t.SolanaTransaction = t.SolanaTransaction.WithDecodedReason(reason)
	return t
}

var _ TransactionEvent = SolanaTransactionEvent{}
