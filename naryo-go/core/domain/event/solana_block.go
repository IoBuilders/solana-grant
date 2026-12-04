package event

import (
	"github.com/google/uuid"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

// SolanaBlockEvent is the Solana implementation of BlockEvent.
type SolanaBlockEvent struct {
	nodeID       uuid.UUID
	transactions []SolanaTransaction
	slot         uint64
	blockhash    string
	blockTime    *int64 // nullable, unix seconds
}

func NewSolanaBlockEvent(nodeID uuid.UUID, slot uint64, blockhash string, blockTime *int64, transactions []SolanaTransaction) (SolanaBlockEvent, error) {
	if nodeID == uuid.Nil {
		return SolanaBlockEvent{}, domainerrors.NewEmptyFieldError("NodeID", "SolanaBlockEvent")
	}
	if blockhash == "" {
		return SolanaBlockEvent{}, domainerrors.NewEmptyFieldError("Blockhash", "SolanaBlockEvent")
	}
	if transactions == nil {
		transactions = []SolanaTransaction{}
	}
	return SolanaBlockEvent{
		nodeID:       nodeID,
		transactions: transactions,
		slot:         slot,
		blockhash:    blockhash,
		blockTime:    blockTime,
	}, nil
}

func (b SolanaBlockEvent) EventID() uuid.UUID {
	return GenID(b.nodeID, b.blockhash)
}

func (b SolanaBlockEvent) EventType() Type {
	return TypeBlock
}

func (b SolanaBlockEvent) NodeID() uuid.UUID {
	return b.nodeID
}

// Transactions returns the block's transactions as the protocol-agnostic
// BlockTransaction; SolanaTransactions returns them as they are.
func (b SolanaBlockEvent) Transactions() []BlockTransaction {
	transactions := make([]BlockTransaction, len(b.transactions))
	for i, tx := range b.transactions {
		transactions[i] = tx
	}
	return transactions
}

func (b SolanaBlockEvent) SolanaTransactions() []SolanaTransaction {
	return b.transactions
}

func (b SolanaBlockEvent) Slot() uint64 {
	return b.slot
}

func (b SolanaBlockEvent) Blockhash() string {
	return b.blockhash
}

// BlockTime is the block's unix time in seconds, or nil when the node
// doesn't know it.
func (b SolanaBlockEvent) BlockTime() *int64 {
	return b.blockTime
}

var _ BlockEvent = SolanaBlockEvent{}
