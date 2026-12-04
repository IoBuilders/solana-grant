//go:build test

package persistencegormhealthchecks

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/observability/health"
)

// newPingMonitoredDB returns a *sql.DB backed by sqlmock with ping monitoring
// on, so each test controls exactly what the checker's PingContext returns.
func newPingMonitoredDB(t *testing.T) (*sql.DB, sqlmock.Sqlmock) {
	t.Helper()

	sqlDB, mock, err := sqlmock.New(sqlmock.MonitorPingsOption(true))
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	return sqlDB, mock
}

func TestDatabaseChecker_Name(t *testing.T) {
	db, _ := newPingMonitoredDB(t)

	checker := NewDatabaseChecker("postgres", db)

	assert.Equal(t, "postgres", checker.Name())
}

func TestDatabaseChecker_Check(t *testing.T) {
	t.Run("UpWhenPingSucceeds", func(t *testing.T) {
		db, mock := newPingMonitoredDB(t)
		mock.ExpectPing()

		result := NewDatabaseChecker("postgres", db).Check(context.Background())

		assert.Equal(t, health.StatusUp, result.Status)
		assert.Empty(t, result.Error)
		assert.NotEmpty(t, result.ResponseTime)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("DownWhenPingFails", func(t *testing.T) {
		db, mock := newPingMonitoredDB(t)
		mock.ExpectPing().WillReturnError(errors.New("connection refused"))

		result := NewDatabaseChecker("postgres", db).Check(context.Background())

		assert.Equal(t, health.StatusDown, result.Status)
		assert.Equal(t, "ping failed: connection refused", result.Error)
		assert.NotEmpty(t, result.ResponseTime)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("DownWhenDBIsClosed", func(t *testing.T) {
		// database/sql itself rejects a ping on a closed pool, before the
		// driver is reached.
		db, mock := newPingMonitoredDB(t)
		mock.ExpectClose()
		require.NoError(t, db.Close())

		result := NewDatabaseChecker("postgres", db).Check(context.Background())

		assert.Equal(t, health.StatusDown, result.Status)
		assert.Equal(t, "ping failed: sql: database is closed", result.Error)
		assert.NotEmpty(t, result.ResponseTime)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}
