package db

import (
	"gorm.io/gorm"
)

type GormTransaction struct {
	Tx *gorm.DB
}

// NewGormTransaction begins a transaction on db. It returns the error from
// Begin instead of a transaction that would fail only on Commit, after the
// queries meant to run in it had already been auto-committed outside it.
func NewGormTransaction(db *gorm.DB) (GormTransaction, error) {
	tx := db.Begin()
	if tx.Error != nil {
		return GormTransaction{}, tx.Error
	}
	return GormTransaction{Tx: tx}, nil
}

func (t GormTransaction) Commit() error {
	return t.Tx.Commit().Error

}

func (t GormTransaction) Rollback() error {
	return t.Tx.Rollback().Error
}
