package event

// RawTransactionEvent is the event that will be dispatched when using a subscriber for transactions,
// to differentiate to TransactionEvent.
type RawTransactionEvent interface {
	Event
	Transaction() BlockTransaction
}
