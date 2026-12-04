package filter

// TransactionStatus is the outcome of a transaction that a TransactionFilter
// matches against: whether the transaction succeeded or failed on chain. The
// commitment level is configured on the Node, not here.
type TransactionStatus string

const (
	TransactionStatusSuccess TransactionStatus = "SUCCESS"
	TransactionStatusFailed  TransactionStatus = "FAILED"
)

func (s TransactionStatus) IsValid() bool {
	switch s {
	case TransactionStatusSuccess, TransactionStatusFailed:
		return true
	}
	return false
}

func (s TransactionStatus) String() string {
	return string(s)
}

func AllTransactionStatuses() []TransactionStatus {
	return []TransactionStatus{
		TransactionStatusSuccess,
		TransactionStatusFailed,
	}
}

// statusOf maps a transaction's binary HasError() to a TransactionStatus.
func statusOf(hasError bool) TransactionStatus {
	if hasError {
		return TransactionStatusFailed
	}
	return TransactionStatusSuccess
}
