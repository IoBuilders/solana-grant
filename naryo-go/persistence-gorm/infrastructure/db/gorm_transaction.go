package db

import (
	"sync"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/db"
	"gorm.io/gorm"
)

type GormTransaction struct {
	Tx *gorm.DB

	mu          sync.Mutex
	afterCommit []func()
}

// NewGormTransaction begins a transaction on db. It returns the error from
// Begin instead of a transaction that would fail only on Commit, after the
// queries meant to run in it had already been auto-committed outside it.
func NewGormTransaction(db *gorm.DB) (*GormTransaction, error) {
	tx := db.Begin()
	if tx.Error != nil {
		return nil, tx.Error
	}
	return &GormTransaction{Tx: tx}, nil
}

// Commit commits the transaction and, only if that succeeds, runs the
// callbacks registered with AfterCommit, in registration order.
func (t *GormTransaction) Commit() error {
	if err := t.Tx.Commit().Error; err != nil {
		return err
	}
	t.mu.Lock()
	callbacks := t.afterCommit
	t.afterCommit = nil
	t.mu.Unlock()
	for _, fn := range callbacks {
		fn()
	}
	return nil
}

// Rollback rolls the transaction back and discards the callbacks registered
// with AfterCommit.
func (t *GormTransaction) Rollback() error {
	t.mu.Lock()
	t.afterCommit = nil
	t.mu.Unlock()
	return t.Tx.Rollback().Error
}

func (t *GormTransaction) AfterCommit(fn func()) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.afterCommit = append(t.afterCommit, fn)
}

var _ db.Transaction = (*GormTransaction)(nil)
