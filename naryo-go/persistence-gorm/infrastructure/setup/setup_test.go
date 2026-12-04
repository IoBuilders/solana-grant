//go:build test

package persistencegormsetup

import (
	"context"
	"database/sql"
	"flag"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

// resetFlags lets coreconfig.LoadConfig re-register its "config" flag on
// each test call without panicking: LoadConfig calls flag.String("config",
// ...) on every invocation, and registering the same flag twice on the
// process-global flag.CommandLine panics.
func resetFlags(t *testing.T) {
	t.Helper()
	flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
}

func TestSetup_LoadConfigError_RootPropertyNotFound(t *testing.T) {
	resetFlags(t)
	t.Setenv("CONFIG_PATH", "")

	module, err := Setup(context.Background(), "naryo:\n  database:\n    url: postgres://localhost/db\n", "nonexistent", nil)

	assert.ErrorContains(t, err, "root property")
	assert.Nil(t, module)
}

// TestSetup_MissingDatabaseUrl_ReturnsValidationErrorWithoutConnecting covers
// the one Setup failure reachable without a real Postgres server: an invalid
// database config fails dbConfigManager.Load before newPostgresDB ever runs,
// so no connection is attempted.
func TestSetup_MissingDatabaseUrl_ReturnsValidationErrorWithoutConnecting(t *testing.T) {
	resetFlags(t)
	t.Setenv("CONFIG_PATH", "")

	yaml := "naryo:\n  database:\n    maxOpenConnections: 10\n"

	module, err := Setup(context.Background(), yaml, "naryo", nil)

	assert.ErrorIs(t, err, domainerrors.ErrValidation)
	assert.Nil(t, module)
}

// newLazyModule builds a module around a *sql.DB from sql.Open, which never dials until first use,
// so Close can be exercised without a Postgres server. "pgx" is registered by gorm's postgres driver.
func newLazyModule(t *testing.T) (*PersistenceGormModule, *sql.DB) {
	t.Helper()
	sqlDB, err := sql.Open("pgx", "postgres://user:pass@127.0.0.1:1/db")
	require.NoError(t, err)
	return &PersistenceGormModule{SqlDB: sqlDB}, sqlDB
}

func TestPersistenceGormModule_Close_ClosesConnectionPool(t *testing.T) {
	module, sqlDB := newLazyModule(t)

	require.NoError(t, module.Close(context.Background()))

	assert.ErrorContains(t, sqlDB.PingContext(context.Background()), "sql: database is closed")
}

func TestPersistenceGormModule_Close_SecondCallIsNoOp(t *testing.T) {
	module, _ := newLazyModule(t)

	require.NoError(t, module.Close(context.Background()))
	assert.NoError(t, module.Close(context.Background()))
}

func TestPersistenceGormModule_Close_NilModule(t *testing.T) {
	var module *PersistenceGormModule

	assert.NoError(t, module.Close(context.Background()))
}

func TestPersistenceGormModule_Close_WithoutPool(t *testing.T) {
	assert.NoError(t, (&PersistenceGormModule{}).Close(context.Background()))
}
