package event

import "github.com/google/uuid"

type SolanaRawTransactionEvent struct {
	SolanaTransaction
}

func NewSolanaRawTransactionEvent(nodeID uuid.UUID, signature string, slot uint64, instructions []InstructionData, accounts []string, logs []string, err *string) (SolanaRawTransactionEvent, error) {
	tx, txErr := NewSolanaTransaction(nodeID, signature, slot, instructions, accounts, logs, err)
	if txErr != nil {
		return SolanaRawTransactionEvent{}, txErr
	}
	return tx.ToSolanaRawTransactionEvent(), nil
}

func (t SolanaRawTransactionEvent) Transaction() BlockTransaction {
	return t.SolanaTransaction
}

func (t SolanaRawTransactionEvent) EventID() uuid.UUID {
	return GenID(t.nodeID, t.EventType().String()+t.signature)
}

func (t SolanaRawTransactionEvent) EventType() Type {
	return TypeRawTransaction
}

func (t SolanaRawTransactionEvent) HasError() bool {
	return t.err != nil
}

var _ RawTransactionEvent = SolanaRawTransactionEvent{}
