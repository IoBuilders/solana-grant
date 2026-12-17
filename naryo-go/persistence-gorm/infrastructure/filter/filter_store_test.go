//go:build test

package filter

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter/solana"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/store"
)

const (
	testMintAddress    = "So11111111111111111111111111111111111111112"
	testProgramAddress = "TokenkegQfeZyiNwAJbNbGKPFXCWuBvf9Ss623VQ5DA"
)

func newMockedFilterStore(t *testing.T) (*FilterStore, sqlmock.Sqlmock) {
	t.Helper()

	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	gormDB, err := gorm.Open(postgres.New(postgres.Config{
		Conn: sqlDB,
	}), &gorm.Config{})
	require.NoError(t, err)

	mock.MatchExpectationsInOrder(true)

	return NewGormFilterStore(gormDB, nil), mock
}

func mustSplEventFilter(t *testing.T) *filter.EventFilter {
	t.Helper()
	mint := testMintAddress
	program := testProgramAddress
	spec, err := solana.NewSplNativeSpecification(solana.SplInstructionMintTo, &mint)
	require.NoError(t, err)
	f, err := filter.NewEventFilter(uuid.New(), "mints", uuid.New(), filter.ScopeContract, &program, spec, nil, nil)
	require.NoError(t, err)
	return f
}

func mustTransactionFilter(t *testing.T) *filter.TransactionFilter {
	t.Helper()
	f, err := filter.NewTransactionFilter(
		uuid.New(), "failed-mints", uuid.New(), filter.IdentifierTypeAddresses, []string{testMintAddress},
		[]filter.TransactionStatus{filter.TransactionStatusFailed},
	)
	require.NoError(t, err)
	return f
}

func expectCount(mock sqlmock.Sqlmock, table string, id uuid.UUID, count int) {
	mock.ExpectQuery(`SELECT count\(\*\) FROM "` + table + `" WHERE id = \$1`).
		WithArgs(id).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(count))
}

func TestFilterStore_Save(t *testing.T) {
	t.Run("EventFilterAbsent", func(t *testing.T) {
		s, mock := newMockedFilterStore(t)
		f := mustSplEventFilter(t)
		mock.ExpectBegin()
		expectCount(mock, "event_filters", f.ID(), 0)
		// One exec per table touched: the filter and its specification.
		mock.ExpectExec(`INSERT INTO "event_filters"`).WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectExec(`INSERT INTO "spl_native_specifications"`).WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectCommit()

		err := s.Save(context.Background(), f)

		assert.NoError(t, err)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("EventFilterAlreadyStored", func(t *testing.T) {
		s, mock := newMockedFilterStore(t)
		f := mustSplEventFilter(t)
		mock.ExpectBegin()
		expectCount(mock, "event_filters", f.ID(), 1)
		mock.ExpectCommit()

		err := s.Save(context.Background(), f)

		assert.NoError(t, err)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("TransactionFilterAbsent", func(t *testing.T) {
		s, mock := newMockedFilterStore(t)
		f := mustTransactionFilter(t)
		mock.ExpectBegin()
		expectCount(mock, "transaction_filters", f.ID(), 0)
		mock.ExpectExec(`INSERT INTO "transaction_filters"`).WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectCommit()

		err := s.Save(context.Background(), f)

		assert.NoError(t, err)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("TransactionFilterAlreadyStored", func(t *testing.T) {
		s, mock := newMockedFilterStore(t)
		f := mustTransactionFilter(t)
		mock.ExpectBegin()
		expectCount(mock, "transaction_filters", f.ID(), 1)
		mock.ExpectCommit()

		err := s.Save(context.Background(), f)

		assert.NoError(t, err)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("WrapsPersistenceFailure", func(t *testing.T) {
		s, mock := newMockedFilterStore(t)
		f := mustTransactionFilter(t)
		dbErr := errors.New("connection reset")
		mock.ExpectBegin()
		expectCount(mock, "transaction_filters", f.ID(), 0)
		mock.ExpectExec(`INSERT INTO "transaction_filters"`).WillReturnError(dbErr)
		mock.ExpectRollback()

		err := s.Save(context.Background(), f)

		assert.ErrorIs(t, err, dbErr)
		assert.ErrorContains(t, err, "gorm filter store:")
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("UnsupportedFilterType", func(t *testing.T) {
		s, mock := newMockedFilterStore(t)

		err := s.Save(context.Background(), nil)

		assert.ErrorContains(t, err, "gorm filter store: unsupported filter type")
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestFilterStore_SaveAll(t *testing.T) {
	t.Run("AllAbsent_SingleTransaction", func(t *testing.T) {
		s, mock := newMockedFilterStore(t)
		eventFilter := mustSplEventFilter(t)
		transactionFilter := mustTransactionFilter(t)
		mock.ExpectBegin()
		expectCount(mock, "event_filters", eventFilter.ID(), 0)
		mock.ExpectExec(`INSERT INTO "event_filters"`).WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectExec(`INSERT INTO "spl_native_specifications"`).WillReturnResult(sqlmock.NewResult(1, 1))
		expectCount(mock, "transaction_filters", transactionFilter.ID(), 0)
		mock.ExpectExec(`INSERT INTO "transaction_filters"`).WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectCommit()

		err := s.SaveAll(context.Background(), []filter.Filter{eventFilter, transactionFilter})

		assert.NoError(t, err)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("SkipsAlreadyStored", func(t *testing.T) {
		s, mock := newMockedFilterStore(t)
		eventFilter := mustSplEventFilter(t)
		transactionFilter := mustTransactionFilter(t)
		mock.ExpectBegin()
		expectCount(mock, "event_filters", eventFilter.ID(), 1)
		expectCount(mock, "transaction_filters", transactionFilter.ID(), 0)
		mock.ExpectExec(`INSERT INTO "transaction_filters"`).WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectCommit()

		err := s.SaveAll(context.Background(), []filter.Filter{eventFilter, transactionFilter})

		assert.NoError(t, err)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("FailureRollsBackEverything", func(t *testing.T) {
		s, mock := newMockedFilterStore(t)
		eventFilter := mustSplEventFilter(t)
		transactionFilter := mustTransactionFilter(t)
		dbErr := errors.New("connection reset")
		mock.ExpectBegin()
		expectCount(mock, "event_filters", eventFilter.ID(), 0)
		mock.ExpectExec(`INSERT INTO "event_filters"`).WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectExec(`INSERT INTO "spl_native_specifications"`).WillReturnResult(sqlmock.NewResult(1, 1))
		expectCount(mock, "transaction_filters", transactionFilter.ID(), 0)
		mock.ExpectExec(`INSERT INTO "transaction_filters"`).WillReturnError(dbErr)
		mock.ExpectRollback()

		err := s.SaveAll(context.Background(), []filter.Filter{eventFilter, transactionFilter})

		assert.ErrorIs(t, err, dbErr)
		assert.ErrorContains(t, err, "gorm filter store:")
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("UnsupportedFilterType_NoWrites", func(t *testing.T) {
		s, mock := newMockedFilterStore(t)

		err := s.SaveAll(context.Background(), []filter.Filter{mustTransactionFilter(t), nil})

		assert.ErrorContains(t, err, "gorm filter store: unsupported filter type")
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("Empty_NoWrites", func(t *testing.T) {
		s, mock := newMockedFilterStore(t)

		err := s.SaveAll(context.Background(), nil)

		assert.NoError(t, err)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestFilterStore_Supports(t *testing.T) {
	s := NewGormFilterStore(&gorm.DB{}, nil)

	assert.True(t, s.Supports(store.TypeGorm, reflect.TypeFor[filter.Filter]()))
	assert.False(t, s.Supports(store.TypeGorm, reflect.TypeFor[*filter.EventFilter]()))
}
