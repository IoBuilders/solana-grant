//go:build test

package infrastructure

import (
	"context"
	"database/sql"
	"reflect"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	appstore "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/store"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/store"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/persistence-gorm/infrastructure/db"
)

func TestBase_Supports(t *testing.T) {
	s := NewBaseStore[event.TransactionEvent](nil, nil)

	t.Run("MatchingBackendAndDataKind", func(t *testing.T) {
		assert.True(t, s.Supports(store.TypeGorm, reflect.TypeFor[event.TransactionEvent]()))
	})

	t.Run("WrongBackend", func(t *testing.T) {
		assert.False(t, s.Supports(store.Type("MONGO"), reflect.TypeFor[event.TransactionEvent]()))
		assert.False(t, s.Supports(store.Type(""), reflect.TypeFor[event.TransactionEvent]()))
	})

	t.Run("WrongDataKind", func(t *testing.T) {
		assert.False(t, s.Supports(store.TypeGorm, reflect.TypeFor[event.BlockEvent]()))
		assert.False(t, s.Supports(store.TypeGorm, reflect.TypeFor[event.ContractEvent]()))
	})

	t.Run("ConcreteChainTypeIsNotMatched", func(t *testing.T) {
		assert.False(t, s.Supports(store.TypeGorm, reflect.TypeFor[event.SolanaTransactionEvent]()))
	})

	t.Run("NilDataKind", func(t *testing.T) {
		assert.False(t, s.Supports(store.TypeGorm, nil))
	})
}

// Each instantiation answers for its own D, which is what lets a process holding
// several stores route by data kind.
func TestBase_SupportsIsPerInstantiation(t *testing.T) {
	transactions := NewBaseStore[event.TransactionEvent](nil, nil)
	blocks := NewBaseStore[event.BlockEvent](nil, nil)

	assert.True(t, transactions.Supports(store.TypeGorm, reflect.TypeFor[event.TransactionEvent]()))
	assert.False(t, blocks.Supports(store.TypeGorm, reflect.TypeFor[event.TransactionEvent]()))
	assert.True(t, blocks.Supports(store.TypeGorm, reflect.TypeFor[event.BlockEvent]()))
}

// --- fitness for purpose ---
//
// The helper only earns its place if embedding it, plus the operations a store
// implements itself, adds up to the core port. The assertions below make the
// compiler prove that: a drift between this Supports and Store's would break
// them, which no runtime test would catch.

// stubTransactionStore is the minimum a concrete store adds on top of the helper.
type stubTransactionStore struct {
	BaseStore[event.TransactionEvent]
}

func (stubTransactionStore) Save(context.Context, event.TransactionEvent) error {
	return nil
}

// stubBlockStore covers the one store shape that adds an operation of its own.
type stubBlockStore struct {
	BaseStore[event.BlockEvent]
}

func (stubBlockStore) Save(context.Context, event.BlockEvent) error {
	return nil
}

func (stubBlockStore) GetLatest(context.Context, uuid.UUID) (uint64, error) {
	return 0, nil
}

var (
	_ appstore.TransactionEventStore[event.TransactionEvent] = stubTransactionStore{}
	_ appstore.BlockEventStore[event.BlockEvent]             = stubBlockStore{}
)

// Supports must still route correctly when reached through the port rather than
// through the concrete type.
func TestBase_SupportsThroughPort(t *testing.T) {
	db := &gorm.DB{}
	var s appstore.TransactionEventStore[event.TransactionEvent] = stubTransactionStore{
		BaseStore: NewBaseStore[event.TransactionEvent](db, nil),
	}

	assert.True(t, s.Supports(store.TypeGorm, reflect.TypeFor[event.TransactionEvent]()))
	assert.False(t, s.Supports(store.TypeGorm, reflect.TypeFor[event.BlockEvent]()))
	assert.False(t, s.Supports(store.Type("MONGO"), reflect.TypeFor[event.TransactionEvent]()))
}

type ctxKey struct{}

// The embedded db reaches the concrete store, so it does not need a field of its
// own. DB(ctx) returns a new session bound to ctx, so the check is on the
// underlying connection rather than on pointer identity.
func TestBase_ProvidesDBToEmbedder(t *testing.T) {
	gormDB, sqlDB, _ := newSQLMockGormDB(t)
	s := stubTransactionStore{BaseStore: NewBaseStore[event.TransactionEvent](gormDB, nil)}
	ctx := context.WithValue(context.Background(), ctxKey{}, "value")

	got := s.DB(ctx)

	gotSQLDB, err := got.DB()
	require.NoError(t, err)
	assert.Same(t, sqlDB, gotSQLDB)
	assert.Equal(t, ctx, got.Statement.Context)
}

// newSQLMockGormDB opens a postgres GORM handle over a fresh sqlmock
// connection.
func newSQLMockGormDB(t *testing.T) (*gorm.DB, *sql.DB, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	require.NoError(t, err)
	return gormDB, sqlDB, mock
}

// DB(ctx) routes a query into the transaction the context carries, so a
// trigger and the dispatcher's consumer status update commit or roll back
// together; it falls back to the store's own connection whenever that
// transaction cannot be used.
func TestBase_DB_Transaction(t *testing.T) {
	t.Run("NoTransactionInContextUsesStoreDB", func(t *testing.T) {
		gormDB, sqlDB, _ := newSQLMockGormDB(t)
		s := NewBaseStore[event.TransactionEvent](gormDB, db.NewGormTransactionManager(gormDB))
		ctx := context.WithValue(context.Background(), ctxKey{}, "value")

		got := s.DB(ctx)

		_, inTx := got.Statement.ConnPool.(*sql.Tx)
		assert.False(t, inTx)
		gotSQLDB, err := got.DB()
		require.NoError(t, err)
		assert.Same(t, sqlDB, gotSQLDB)
		assert.Equal(t, ctx, got.Statement.Context)
	})

	t.Run("TransactionOnSameDBIsUsed", func(t *testing.T) {
		gormDB, _, mock := newSQLMockGormDB(t)
		tm := db.NewGormTransactionManager(gormDB)
		s := NewBaseStore[event.TransactionEvent](gormDB, tm)
		mock.ExpectBegin()
		ctx, err := tm.WithNewTransactionValue(context.Background())
		require.NoError(t, err)
		tx, ok := tm.TransactionValue(ctx).(*db.GormTransaction)
		require.True(t, ok)

		got := s.DB(ctx)

		assert.Same(t, tx.Tx.Statement.ConnPool, got.Statement.ConnPool, "must run inside the context transaction")
		assert.Equal(t, ctx, got.Statement.Context)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("QueriesRunInsideTheTransaction", func(t *testing.T) {
		gormDB, _, mock := newSQLMockGormDB(t)
		tm := db.NewGormTransactionManager(gormDB)
		s := NewBaseStore[event.TransactionEvent](gormDB, tm)
		mock.ExpectBegin()
		ctx, err := tm.WithNewTransactionValue(context.Background())
		require.NoError(t, err)
		// A single Begin and the matching Rollback: the query must not open
		// a transaction of its own.
		mock.ExpectExec(`DELETE FROM probe`).WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectRollback()

		require.NoError(t, s.DB(ctx).Exec("DELETE FROM probe").Error)
		require.NoError(t, tm.TransactionValue(ctx).Rollback())

		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("TransactionOnOtherDBFallsBackToStoreDB", func(t *testing.T) {
		storeDB, storeSQLDB, _ := newSQLMockGormDB(t)
		otherDB, _, otherMock := newSQLMockGormDB(t)
		tm := db.NewGormTransactionManager(otherDB)
		s := NewBaseStore[event.TransactionEvent](storeDB, tm)
		otherMock.ExpectBegin()
		ctx, err := tm.WithNewTransactionValue(context.Background())
		require.NoError(t, err)

		got := s.DB(ctx)

		_, inTx := got.Statement.ConnPool.(*sql.Tx)
		assert.False(t, inTx, "a transaction from another database must not be used")
		gotSQLDB, err := got.DB()
		require.NoError(t, err)
		assert.Same(t, storeSQLDB, gotSQLDB)
		assert.Equal(t, ctx, got.Statement.Context)
	})

}
