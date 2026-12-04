//go:build test

package filter

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/persistence-gorm/infrastructure/filter/persistence"
)

func newMockedFilterSourceProvider(t *testing.T) (*GormFilterSourceProvider, sqlmock.Sqlmock) {
	t.Helper()

	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	gormDB, err := gorm.Open(postgres.New(postgres.Config{
		Conn: sqlDB,
	}), &gorm.Config{})
	require.NoError(t, err)

	mock.MatchExpectationsInOrder(true)

	return NewGormFilterSourceProvider(gormDB), mock
}

var (
	transactionFilterColumns = []string{
		"id", "name", "node_id", "created_at", "updated_at",
		"identifier_type", "value", "statuses",
	}
	eventFilterColumns = []string{
		"id", "name", "node_id", "created_at", "updated_at",
		"scope", "contract_address", "statuses",
	}
)

func addTransactionFilterRow(rows *sqlmock.Rows, id, nodeID uuid.UUID, now time.Time) *sqlmock.Rows {
	return rows.AddRow(id, "tx-filter", nodeID, now, now, "ACCOUNT", `["addr1"]`, `["SUCCESS"]`)
}

func addEventFilterRow(rows *sqlmock.Rows, id, nodeID uuid.UUID, now time.Time) *sqlmock.Rows {
	return rows.AddRow(id, "event-filter", nodeID, now, now, "PROGRAM", nil, `["CONFIRMED"]`)
}

// expectEmptyEventFilterAssociationPreloads matches the RecursivePreload(db, 5) queries
// Load issues for every event filter row it gets back: one SELECT per has-one association
// (anchor_specifications, spl_native_specifications, sync_states, in that deterministic
// order), each returning no rows so the recursion stops there.
func expectEmptyEventFilterAssociationPreloads(mock sqlmock.Sqlmock) {
	mock.ExpectQuery(`SELECT \* FROM "anchor_specifications"`).WillReturnRows(sqlmock.NewRows([]string{}))
	mock.ExpectQuery(`SELECT \* FROM "spl_native_specifications"`).WillReturnRows(sqlmock.NewRows([]string{}))
	mock.ExpectQuery(`SELECT \* FROM "sync_states"`).WillReturnRows(sqlmock.NewRows([]string{}))
}

func TestGormFilterSourceProvider_Load(t *testing.T) {
	t.Run("BothEmpty", func(t *testing.T) {
		sp, mock := newMockedFilterSourceProvider(t)
		mock.ExpectQuery(`SELECT \* FROM "transaction_filters"`).
			WillReturnRows(sqlmock.NewRows(transactionFilterColumns))
		mock.ExpectQuery(`SELECT \* FROM "event_filters"`).
			WillReturnRows(sqlmock.NewRows(eventFilterColumns))

		filters, err := sp.Load(context.Background())

		require.NoError(t, err)
		assert.Empty(t, filters)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("TransactionFiltersOnly", func(t *testing.T) {
		sp, mock := newMockedFilterSourceProvider(t)
		id, nodeID, now := uuid.New(), uuid.New(), time.Now()
		mock.ExpectQuery(`SELECT \* FROM "transaction_filters"`).
			WillReturnRows(addTransactionFilterRow(sqlmock.NewRows(transactionFilterColumns), id, nodeID, now))
		mock.ExpectQuery(`SELECT \* FROM "event_filters"`).
			WillReturnRows(sqlmock.NewRows(eventFilterColumns))

		filters, err := sp.Load(context.Background())

		require.NoError(t, err)
		require.Len(t, filters, 1)
		txFilter, ok := filters[0].(filterpersistence.TransactionFilter)
		require.True(t, ok)
		assert.Equal(t, id, txFilter.ID)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("EventFiltersOnly", func(t *testing.T) {
		sp, mock := newMockedFilterSourceProvider(t)
		id, nodeID, now := uuid.New(), uuid.New(), time.Now()
		mock.ExpectQuery(`SELECT \* FROM "transaction_filters"`).
			WillReturnRows(sqlmock.NewRows(transactionFilterColumns))
		mock.ExpectQuery(`SELECT \* FROM "event_filters"`).
			WillReturnRows(addEventFilterRow(sqlmock.NewRows(eventFilterColumns), id, nodeID, now))
		expectEmptyEventFilterAssociationPreloads(mock)

		filters, err := sp.Load(context.Background())

		require.NoError(t, err)
		require.Len(t, filters, 1)
		eventFilter, ok := filters[0].(filterpersistence.EventFilter)
		require.True(t, ok)
		assert.Equal(t, id, eventFilter.ID)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("BothTransactionAndEventFilters", func(t *testing.T) {
		sp, mock := newMockedFilterSourceProvider(t)
		txID, txNodeID := uuid.New(), uuid.New()
		eventID, eventNodeID := uuid.New(), uuid.New()
		now := time.Now()
		mock.ExpectQuery(`SELECT \* FROM "transaction_filters"`).
			WillReturnRows(addTransactionFilterRow(sqlmock.NewRows(transactionFilterColumns), txID, txNodeID, now))
		mock.ExpectQuery(`SELECT \* FROM "event_filters"`).
			WillReturnRows(addEventFilterRow(sqlmock.NewRows(eventFilterColumns), eventID, eventNodeID, now))
		expectEmptyEventFilterAssociationPreloads(mock)

		filters, err := sp.Load(context.Background())

		require.NoError(t, err)
		require.Len(t, filters, 2)

		txFilter, ok := filters[0].(filterpersistence.TransactionFilter)
		require.True(t, ok)
		assert.Equal(t, txID, txFilter.ID)

		eventFilter, ok := filters[1].(filterpersistence.EventFilter)
		require.True(t, ok)
		assert.Equal(t, eventID, eventFilter.ID)

		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("WrapsTransactionFilterQueryError", func(t *testing.T) {
		sp, mock := newMockedFilterSourceProvider(t)
		dbErr := errors.New("connection reset")
		mock.ExpectQuery(`SELECT \* FROM "transaction_filters"`).WillReturnError(dbErr)

		filters, err := sp.Load(context.Background())

		require.Error(t, err)
		assert.ErrorIs(t, err, dbErr)
		assert.ErrorContains(t, err, "failed to retrieve transaction filters")
		assert.Nil(t, filters)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("WrapsEventFilterQueryError", func(t *testing.T) {
		sp, mock := newMockedFilterSourceProvider(t)
		dbErr := errors.New("connection reset")
		mock.ExpectQuery(`SELECT \* FROM "transaction_filters"`).
			WillReturnRows(sqlmock.NewRows(transactionFilterColumns))
		mock.ExpectQuery(`SELECT \* FROM "event_filters"`).WillReturnError(dbErr)

		filters, err := sp.Load(context.Background())

		require.Error(t, err)
		assert.ErrorIs(t, err, dbErr)
		assert.ErrorContains(t, err, "failed to retrieve event filters")
		assert.Nil(t, filters)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestGormFilterSourceProvider_Priority(t *testing.T) {
	sp := NewGormFilterSourceProvider(&gorm.DB{})

	assert.Equal(t, 0, sp.Priority())
}

func TestNewGormFilterSourceProvider(t *testing.T) {
	db := &gorm.DB{}

	sp := NewGormFilterSourceProvider(db)

	assert.Same(t, db, sp.db)
}
