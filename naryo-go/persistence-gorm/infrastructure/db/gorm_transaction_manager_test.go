//go:build test

package db

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func newMockedTransactionManager(t *testing.T) (*GormTransactionManager, *sql.DB, sqlmock.Sqlmock) {
	t.Helper()

	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	require.NoError(t, err)

	return NewGormTransactionManager(gormDB), sqlDB, mock
}

// gormTransaction returns the GormTransaction stored in ctx, failing the test
// if there is none.
func gormTransaction(t *testing.T, tm *GormTransactionManager, ctx context.Context) *GormTransaction {
	t.Helper()
	tx, ok := tm.TransactionValue(ctx).(*GormTransaction)
	require.True(t, ok, "context must carry a GormTransaction")
	return tx
}

func TestGormTransactionManager_WithNewTransactionValue(t *testing.T) {
	t.Run("BeginsTransactionOnManagerDB", func(t *testing.T) {
		tm, sqlDB, mock := newMockedTransactionManager(t)
		mock.ExpectBegin()

		ctx, err := tm.WithNewTransactionValue(context.Background())
		require.NoError(t, err)

		tx := gormTransaction(t, tm, ctx)
		_, inTx := tx.Tx.Statement.ConnPool.(*sql.Tx)
		assert.True(t, inTx, "the stored transaction must hold an open *sql.Tx")
		txSQLDB, err := tx.Tx.DB()
		require.NoError(t, err)
		assert.Same(t, sqlDB, txSQLDB)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("LeavesParentUntouched", func(t *testing.T) {
		tm, _, mock := newMockedTransactionManager(t)
		mock.ExpectBegin()
		parent := context.Background()

		_, err := tm.WithNewTransactionValue(parent)
		require.NoError(t, err)

		assert.False(t, tm.HasTransactionValue(parent))
		assert.Nil(t, tm.TransactionValue(parent))
	})

	// Unlike WithTransactionValue, it always begins a new transaction, even
	// when the parent already carries one.
	t.Run("ReplacesExistingTransaction", func(t *testing.T) {
		tm, _, mock := newMockedTransactionManager(t)
		mock.ExpectBegin()
		mock.ExpectBegin()
		parent, err := tm.WithNewTransactionValue(context.Background())
		require.NoError(t, err)

		child, err := tm.WithNewTransactionValue(parent)
		require.NoError(t, err)

		assert.NotSame(t,
			gormTransaction(t, tm, parent).Tx.Statement.ConnPool,
			gormTransaction(t, tm, child).Tx.Statement.ConnPool,
		)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	// A failed Begin is reported right away, instead of handing back a
	// transaction that would only fail on Commit after its queries had been
	// auto-committed outside it.
	t.Run("BeginFailureIsReturned", func(t *testing.T) {
		tm, _, mock := newMockedTransactionManager(t)
		beginErr := errors.New("too many connections")
		mock.ExpectBegin().WillReturnError(beginErr)

		ctx, err := tm.WithNewTransactionValue(context.Background())

		require.ErrorIs(t, err, beginErr)
		assert.Nil(t, ctx)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestGormTransactionManager_WithTransactionValue(t *testing.T) {
	t.Run("BeginsTransactionWhenNone", func(t *testing.T) {
		tm, _, mock := newMockedTransactionManager(t)
		mock.ExpectBegin()

		ctx, err := tm.WithTransactionValue(context.Background())
		require.NoError(t, err)

		assert.True(t, tm.HasTransactionValue(ctx))
		gormTransaction(t, tm, ctx)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("BeginFailureIsReturned", func(t *testing.T) {
		tm, _, mock := newMockedTransactionManager(t)
		beginErr := errors.New("too many connections")
		mock.ExpectBegin().WillReturnError(beginErr)

		ctx, err := tm.WithTransactionValue(context.Background())

		require.ErrorIs(t, err, beginErr)
		assert.Nil(t, ctx)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("ReusesExistingTransaction", func(t *testing.T) {
		tm, _, mock := newMockedTransactionManager(t)
		mock.ExpectBegin()
		parent, err := tm.WithNewTransactionValue(context.Background())
		require.NoError(t, err)

		ctx, err := tm.WithTransactionValue(parent)
		require.NoError(t, err)

		// Only the parent's Begin: no second transaction is opened.
		assert.Equal(t, parent, ctx)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestGormTransactionManager_TransactionValue(t *testing.T) {
	t.Run("NilWithoutTransaction", func(t *testing.T) {
		tm, _, _ := newMockedTransactionManager(t)

		assert.Nil(t, tm.TransactionValue(context.Background()))
	})

	t.Run("NilWhenKeyHoldsNonTransaction", func(t *testing.T) {
		tm, _, _ := newMockedTransactionManager(t)
		ctx := context.WithValue(context.Background(), txContextKey{}, "not a transaction")

		assert.Nil(t, tm.TransactionValue(ctx))
	})

	t.Run("CommitReachesDatabase", func(t *testing.T) {
		tm, _, mock := newMockedTransactionManager(t)
		mock.ExpectBegin()
		mock.ExpectCommit()
		ctx, err := tm.WithNewTransactionValue(context.Background())
		require.NoError(t, err)

		require.NoError(t, tm.TransactionValue(ctx).Commit())

		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("RollbackReachesDatabase", func(t *testing.T) {
		tm, _, mock := newMockedTransactionManager(t)
		mock.ExpectBegin()
		mock.ExpectRollback()
		ctx, err := tm.WithNewTransactionValue(context.Background())
		require.NoError(t, err)

		require.NoError(t, tm.TransactionValue(ctx).Rollback())

		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("CommitErrorIsReturned", func(t *testing.T) {
		tm, _, mock := newMockedTransactionManager(t)
		commitErr := errors.New("serialization failure")
		mock.ExpectBegin()
		mock.ExpectCommit().WillReturnError(commitErr)
		ctx, err := tm.WithNewTransactionValue(context.Background())
		require.NoError(t, err)

		err = tm.TransactionValue(ctx).Commit()

		assert.ErrorIs(t, err, commitErr)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestGormTransactionManager_HasTransactionValue(t *testing.T) {
	t.Run("FalseWithoutTransaction", func(t *testing.T) {
		tm, _, _ := newMockedTransactionManager(t)

		assert.False(t, tm.HasTransactionValue(context.Background()))
	})

	t.Run("TrueWithTransaction", func(t *testing.T) {
		tm, _, mock := newMockedTransactionManager(t)
		mock.ExpectBegin()

		ctx, err := tm.WithNewTransactionValue(context.Background())
		require.NoError(t, err)

		assert.True(t, tm.HasTransactionValue(ctx))
	})

	// Agrees with TransactionValue: a value that is not a db.Transaction does
	// not count as a transaction.
	t.Run("FalseWhenKeyHoldsNonTransaction", func(t *testing.T) {
		tm, _, _ := newMockedTransactionManager(t)
		ctx := context.WithValue(context.Background(), txContextKey{}, "not a transaction")

		assert.False(t, tm.HasTransactionValue(ctx))
	})

	// The key is private to this package, so a value stored under an equal
	// string key by another package is not mistaken for a transaction.
	t.Run("IgnoresStringKeyCollision", func(t *testing.T) {
		tm, _, _ := newMockedTransactionManager(t)
		//nolint:staticcheck // deliberately uses a built-in key type to simulate a foreign package
		ctx := context.WithValue(context.Background(), "tx", fakeTransaction{})

		assert.False(t, tm.HasTransactionValue(ctx))
		assert.Nil(t, tm.TransactionValue(ctx))
	})
}

// fakeTransaction is a db.Transaction stored by someone other than the
// manager.
type fakeTransaction struct{}

func (fakeTransaction) Commit() error      { return nil }
func (fakeTransaction) Rollback() error    { return nil }
func (fakeTransaction) AfterCommit(func()) {}
