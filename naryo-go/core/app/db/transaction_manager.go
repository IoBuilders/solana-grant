package db

import (
	"context"
)

type TransactionManager interface {
	// WithTransactionValue returns parent when it already carries a
	// transaction, otherwise a child of parent carrying a new one. It returns
	// an error when the new transaction cannot be begun.
	WithTransactionValue(parent context.Context) (context.Context, error)
	// WithNewTransactionValue returns a child of parent carrying a newly
	// begun transaction. It returns an error when the transaction cannot be
	// begun, so callers never run work they believe is transactional outside
	// a transaction.
	WithNewTransactionValue(parent context.Context) (context.Context, error)
	TransactionValue(ctx context.Context) Transaction
	HasTransactionValue(ctx context.Context) bool
}
