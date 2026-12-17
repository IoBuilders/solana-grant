package infrastructure

import (
	"context"
	"reflect"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/persistence-gorm/infrastructure/db"
	"gorm.io/gorm"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/store"
)

type BaseStore[D any] struct {
	db *gorm.DB
	tm *db.GormTransactionManager
}

func NewBaseStore[D any](db *gorm.DB, tm *db.GormTransactionManager) BaseStore[D] {
	return BaseStore[D]{db: db, tm: tm}
}

func (s BaseStore[D]) DB(ctx context.Context) *gorm.DB {
	val := s.tm.TransactionValue(ctx)
	if val == nil {
		return s.db.WithContext(ctx)
	}

	wrapper, ok := val.(*db.GormTransaction)
	if !ok {
		return s.db.WithContext(ctx)
	}

	wrapperTx := wrapper.Tx
	txDb, errTx := wrapperTx.DB()
	repoDb, errDb := s.db.DB()

	if errTx == nil && errDb == nil && txDb == repoDb {
		return wrapperTx.WithContext(ctx)
	}

	return s.db.WithContext(ctx)
}

func (s BaseStore[D]) Supports(storeType store.Type, dataType reflect.Type) bool {
	return storeType == store.TypeGorm && dataType == reflect.TypeFor[D]()
}
