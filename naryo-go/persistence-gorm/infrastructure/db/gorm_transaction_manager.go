package db

import (
	"context"
	"fmt"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/db"
	"gorm.io/gorm"
)

// txContextKey is the context key the transaction is stored under. It is an
// unexported type so no other package can read or overwrite the value.
type txContextKey struct{}

type GormTransactionManager struct {
	db *gorm.DB
}

func NewGormTransactionManager(db *gorm.DB) *GormTransactionManager {
	return &GormTransactionManager{db: db}
}

func (tm *GormTransactionManager) WithTransactionValue(parent context.Context) (context.Context, error) {
	if tx := tm.TransactionValue(parent); tx != nil {
		return parent, nil
	}
	return tm.WithNewTransactionValue(parent)
}

func (tm *GormTransactionManager) WithNewTransactionValue(parent context.Context) (context.Context, error) {
	tx, err := NewGormTransaction(tm.db)
	if err != nil {
		return nil, fmt.Errorf("gorm transaction manager: begin transaction: %w", err)
	}
	return context.WithValue(parent, txContextKey{}, tx), nil
}

func (tm *GormTransactionManager) TransactionValue(ctx context.Context) db.Transaction {
	val, ok := ctx.Value(txContextKey{}).(db.Transaction)
	if ok {
		return val
	}
	return nil
}

// HasTransactionValue reports whether ctx carries a transaction, consistently
// with TransactionValue.
func (tm *GormTransactionManager) HasTransactionValue(ctx context.Context) bool {
	return tm.TransactionValue(ctx) != nil
}

var _ db.TransactionManager = (*GormTransactionManager)(nil)
