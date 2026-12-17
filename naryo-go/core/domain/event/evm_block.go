package event

import (
	"github.com/google/uuid"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

type EvmBlockEvent struct {
	nodeID       uuid.UUID
	hash         string
	logsBloom    string
	size         uint64
	gasUsed      uint64
	timestamp    uint64
	transactions []EvmTransaction
}

func NewEvmBlockEvent(nodeID uuid.UUID,
	hash string,
	logsBloom string,
	size uint64,
	gasUsed uint64,
	timestamp uint64,
	transactions []EvmTransaction) (EvmBlockEvent, error) {
	if nodeID == uuid.Nil {
		return EvmBlockEvent{}, domainerrors.NewEmptyFieldError("NodeID", "EvmBlockEvent")
	}
	if hash == "" {
		return EvmBlockEvent{}, domainerrors.NewEmptyFieldError("Hash", "EvmBlockEvent")
	}
	if transactions == nil {
		transactions = []EvmTransaction{}
	}
	return EvmBlockEvent{
		nodeID:       nodeID,
		hash:         hash,
		logsBloom:    logsBloom,
		size:         size,
		gasUsed:      gasUsed,
		timestamp:    timestamp,
		transactions: transactions,
	}, nil
}

func (b EvmBlockEvent) EventID() uuid.UUID {
	return GenID(b.nodeID, b.hash)
}

func (b EvmBlockEvent) EventType() Type {
	return TypeBlock
}

func (e EvmBlockEvent) NodeID() uuid.UUID {
	return e.nodeID
}

func (e EvmBlockEvent) Hash() string {
	return e.hash
}

func (e EvmBlockEvent) LogsBloom() string {
	return e.logsBloom
}

func (e EvmBlockEvent) Size() uint64 {
	return e.size
}

func (e EvmBlockEvent) GasUsed() uint64 {
	return e.gasUsed
}

func (e EvmBlockEvent) Timestamp() uint64 {
	return e.timestamp
}

// Transactions returns the block's transactions as the protocol-agnostic
// BlockTransaction; EvmTransactions returns them as they are.
func (b EvmBlockEvent) Transactions() []BlockTransaction {
	transactions := make([]BlockTransaction, len(b.transactions))
	for i, tx := range b.transactions {
		transactions[i] = tx
	}
	return transactions
}

func (b EvmBlockEvent) EvmTransactions() []EvmTransaction {
	return b.transactions
}

var _ BlockEvent = EvmBlockEvent{}
