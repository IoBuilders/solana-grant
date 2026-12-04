//go:build test

package eventstore

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/persistence-gorm/infrastructure/db"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type ctxKey struct{}

// assertStoreUsesDB checks that a store built by newStore queries the
// connection it was given, bound to the caller's context. DB(ctx) returns a
// new *gorm.DB session on every call, so the check is on the underlying
// connection rather than on pointer identity.
func assertStoreUsesDB[S interface {
	DB(ctx context.Context) *gorm.DB
}](t *testing.T, newStore func(*gorm.DB, *db.GormTransactionManager) S) {
	t.Helper()

	sqlDB, _, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	require.NoError(t, err)
	ctx := context.WithValue(context.Background(), ctxKey{}, "value")

	got := newStore(gormDB, db.NewGormTransactionManager(gormDB)).DB(ctx)

	gotSQLDB, err := got.DB()
	require.NoError(t, err)
	assert.Same(t, sqlDB, gotSQLDB)
	assert.Equal(t, ctx, got.Statement.Context)
}
