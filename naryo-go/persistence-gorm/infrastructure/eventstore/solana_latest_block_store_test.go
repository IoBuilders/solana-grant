//go:build test

package eventstore

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/persistence-gorm/infrastructure/db"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func newMockedLatestBlockStore(t *testing.T) (*SolanaLatestBlockStore, sqlmock.Sqlmock) {
	t.Helper()

	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	gormDB, err := gorm.Open(postgres.New(postgres.Config{
		Conn: sqlDB,
	}), &gorm.Config{})
	require.NoError(t, err)

	mock.MatchExpectationsInOrder(false)

	return NewSolanaLatestBlockStore(gormDB, nil, nil), mock
}

// insertOnConflictNodeID matches the upsert statement Save issues: a plain
// insert whose ON CONFLICT target is node_id, so repeated saves for the same
// node update the existing snapshot row instead of piling up new ones.
const insertOnConflictNodeID = `INSERT INTO "solana_latest_blocks".*ON CONFLICT \("node_id"\) DO UPDATE`

func TestSolanaLatestBlockStore_Save(t *testing.T) {
	t.Run("SuccessSolanaBlockEvent", func(t *testing.T) {
		s, mock := newMockedLatestBlockStore(t)
		mock.ExpectBegin()
		// A single upserted row: the latest block is a one-row-per-node
		// snapshot, it has no associations to cascade into.
		mock.ExpectExec(insertOnConflictNodeID).WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectCommit()

		err := s.Save(context.Background(), newSolanaBlockEvent(t))

		assert.NoError(t, err)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("RawTransactionEventIsRejected", func(t *testing.T) {
		s, _ := newMockedLatestBlockStore(t)

		e, err := event.NewSolanaRawTransactionEvent(uuid.New(), "TxSig1", 1, nil, nil, nil, nil)
		require.NoError(t, err)

		err = s.Save(context.Background(), e)

		assert.ErrorContains(t, err, "unsupported latest block store event type: event.SolanaRawTransactionEvent")
	})

	t.Run("WrongEventType", func(t *testing.T) {
		s, _ := newMockedLatestBlockStore(t)

		err := s.Save(context.Background(), event.SolanaTransactionEvent{})

		require.Error(t, err)
		assert.ErrorContains(t, err, "unsupported latest block store event type: event.SolanaTransactionEvent")
	})

	t.Run("IgnoresBlockTransactions", func(t *testing.T) {
		s, mock := newMockedLatestBlockStore(t)
		nodeID := uuid.New()
		mock.ExpectBegin()
		// Only the snapshot row: the block's transactions are persisted by
		// SolanaBlockEventStore, never by this one.
		mock.ExpectExec(insertOnConflictNodeID).WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectCommit()

		blockEvent := newSolanaBlockEvent(t, func(f *solanaBlockEventFixture) {
			f.nodeID = nodeID
		}, withTransaction(nodeID, 42))

		err := s.Save(context.Background(), blockEvent)

		assert.NoError(t, err)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("WrapsPersistenceFailure", func(t *testing.T) {
		s, mock := newMockedLatestBlockStore(t)
		dbErr := errors.New("connection reset")
		mock.ExpectBegin()
		mock.ExpectExec(insertOnConflictNodeID).WillReturnError(dbErr)
		mock.ExpectRollback()

		err := s.Save(context.Background(), newSolanaBlockEvent(t))

		require.Error(t, err)
		assert.ErrorIs(t, err, dbErr)
		assert.ErrorContains(t, err, "gorm solana latest block store:")
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

// insertOnConflictNodeIDIfHigher matches the upsert statement Advance issues:
// the conflicting row's slot and updated_at are only overwritten when the
// incoming slot is strictly higher, so a stale or repeated slot leaves the
// row (updated_at included) untouched.
const insertOnConflictNodeIDIfHigher = `INSERT INTO "solana_latest_blocks".*ON CONFLICT \("node_id"\) DO UPDATE SET "slot"=excluded\.slot,"updated_at"=excluded\.updated_at WHERE excluded\.slot > solana_latest_blocks\.slot`

func TestSolanaLatestBlockStore_Advance(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		s, mock := newMockedLatestBlockStore(t)
		nodeID := uuid.New()
		mock.ExpectBegin()
		mock.ExpectExec(insertOnConflictNodeIDIfHigher).
			WithArgs(sqlmock.AnyArg(), nodeID, uint64(42), sqlmock.AnyArg(), sqlmock.AnyArg()).
			WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectCommit()

		err := s.Advance(context.Background(), nodeID, 42)

		assert.NoError(t, err)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("NotHigherSlotIsNoOp", func(t *testing.T) {
		// The WHERE guard filters out the update when the stored slot is
		// already >= the incoming one: Postgres reports zero affected rows,
		// which is not an error.
		s, mock := newMockedLatestBlockStore(t)
		nodeID := uuid.New()
		mock.ExpectBegin()
		mock.ExpectExec(insertOnConflictNodeIDIfHigher).
			WithArgs(sqlmock.AnyArg(), nodeID, uint64(41), sqlmock.AnyArg(), sqlmock.AnyArg()).
			WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()

		err := s.Advance(context.Background(), nodeID, 41)

		assert.NoError(t, err)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("WrapsPersistenceFailure", func(t *testing.T) {
		s, mock := newMockedLatestBlockStore(t)
		dbErr := errors.New("connection reset")
		mock.ExpectBegin()
		mock.ExpectExec(insertOnConflictNodeIDIfHigher).WillReturnError(dbErr)
		mock.ExpectRollback()

		err := s.Advance(context.Background(), uuid.New(), 42)

		require.Error(t, err)
		assert.ErrorIs(t, err, dbErr)
		assert.ErrorContains(t, err, "gorm solana latest block store:")
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestSolanaLatestBlockStore_Get(t *testing.T) {
	columns := []string{"id", "node_id", "slot", "blockhash", "block_time", "created_at", "updated_at"}

	t.Run("Success", func(t *testing.T) {
		s, mock := newMockedLatestBlockStore(t)
		nodeID := uuid.New()
		createdAt := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
		updatedAt := time.Date(2026, 11, 30, 12, 34, 56, 0, time.UTC)
		mock.ExpectQuery(`SELECT \* FROM "solana_latest_blocks" WHERE node_id.*LIMIT`).WithArgs(nodeID, sqlmock.AnyArg()).
			WillReturnRows(sqlmock.NewRows(columns).
				AddRow(uuid.New(), nodeID, uint64(99), "5VERv8NMvzbJMEkV8xnrLkEaWRtSz9CosKDYjCJjBRnbJ", nil, createdAt, updatedAt))

		slot, gotUpdatedAt, err := s.Get(context.Background(), nodeID)

		require.NoError(t, err)
		assert.Equal(t, uint64(99), slot)
		// updated_at, not created_at: it is when the slot last advanced.
		assert.True(t, updatedAt.Equal(gotUpdatedAt), "want %s, got %s", updatedAt, gotUpdatedAt)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("FiltersByNode", func(t *testing.T) {
		// Two nodes each have their own snapshot row; Get must only ever
		// query for the requested node, not just the first row it finds.
		s, mock := newMockedLatestBlockStore(t)
		nodeID := uuid.New()
		otherNodeID := uuid.New()
		createdAt := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
		updatedAt := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
		otherUpdatedAt := time.Date(2026, 11, 29, 8, 0, 0, 0, time.UTC)
		mock.ExpectQuery(`SELECT \* FROM "solana_latest_blocks" WHERE node_id.*LIMIT`).WithArgs(nodeID, sqlmock.AnyArg()).
			WillReturnRows(sqlmock.NewRows(columns).
				AddRow(uuid.New(), nodeID, uint64(7), "5VERv8NMvzbJMEkV8xnrLkEaWRtSz9CosKDYjCJjBRnbJ", nil, createdAt, updatedAt))
		mock.ExpectQuery(`SELECT \* FROM "solana_latest_blocks" WHERE node_id.*LIMIT`).WithArgs(otherNodeID, sqlmock.AnyArg()).
			WillReturnRows(sqlmock.NewRows(columns).
				AddRow(uuid.New(), otherNodeID, uint64(123), "5VERv8NMvzbJMEkV8xnrLkEaWRtSz9CosKDYjCJjBRnbJ", nil, createdAt, otherUpdatedAt))

		slot, gotUpdatedAt, err := s.Get(context.Background(), nodeID)
		require.NoError(t, err)
		assert.Equal(t, uint64(7), slot)
		assert.True(t, updatedAt.Equal(gotUpdatedAt), "want %s, got %s", updatedAt, gotUpdatedAt)

		otherSlot, gotOtherUpdatedAt, err := s.Get(context.Background(), otherNodeID)
		require.NoError(t, err)
		assert.Equal(t, uint64(123), otherSlot)
		assert.True(t, otherUpdatedAt.Equal(gotOtherUpdatedAt), "want %s, got %s", otherUpdatedAt, gotOtherUpdatedAt)

		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("NotFoundReturnsZeroValues", func(t *testing.T) {
		s, mock := newMockedLatestBlockStore(t)
		nodeID := uuid.New()
		mock.ExpectQuery(`SELECT \* FROM "solana_latest_blocks" WHERE node_id.*LIMIT`).WithArgs(nodeID, sqlmock.AnyArg()).
			WillReturnRows(sqlmock.NewRows(columns))

		// A node that never advanced has no row: zero slot and zero time, which
		// callers use to tell "no checkpoint yet" apart from a stale one.
		slot, updatedAt, err := s.Get(context.Background(), nodeID)

		require.NoError(t, err)
		assert.Equal(t, uint64(0), slot)
		assert.True(t, updatedAt.IsZero())
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("WrapsUnexpectedError", func(t *testing.T) {
		s, mock := newMockedLatestBlockStore(t)
		nodeID := uuid.New()
		dbErr := errors.New("connection reset")
		mock.ExpectQuery(`SELECT \* FROM "solana_latest_blocks" WHERE node_id.*LIMIT`).WithArgs(nodeID, sqlmock.AnyArg()).
			WillReturnError(dbErr)

		slot, updatedAt, err := s.Get(context.Background(), nodeID)

		require.Error(t, err)
		assert.ErrorIs(t, err, dbErr)
		assert.ErrorContains(t, err, "gorm solana latest block store:")
		assert.Equal(t, uint64(0), slot)
		assert.True(t, updatedAt.IsZero())
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestNewSolanaLatestBlockStore(t *testing.T) {
	assertStoreUsesDB(t, func(gormDB *gorm.DB, tm *db.GormTransactionManager) *SolanaLatestBlockStore {
		return NewSolanaLatestBlockStore(gormDB, tm, nil)
	})
}
