//go:build test

package db

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGormTransaction_AfterCommit(t *testing.T) {
	t.Run("RunsCallbacksInOrderAfterASuccessfulCommit", func(t *testing.T) {
		tm, _, mock := newMockedTransactionManager(t)
		mock.ExpectBegin()
		mock.ExpectCommit()
		ctx, err := tm.WithNewTransactionValue(context.Background())
		require.NoError(t, err)
		tx := gormTransaction(t, tm, ctx)

		var calls []string
		tx.AfterCommit(func() { calls = append(calls, "first") })
		tx.AfterCommit(func() { calls = append(calls, "second") })
		assert.Empty(t, calls, "callbacks must wait for the commit")

		require.NoError(t, tx.Commit())
		assert.Equal(t, []string{"first", "second"}, calls)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("RegisteredThroughTheContextReachTheSameTransaction", func(t *testing.T) {
		tm, _, mock := newMockedTransactionManager(t)
		mock.ExpectBegin()
		mock.ExpectCommit()
		ctx, err := tm.WithNewTransactionValue(context.Background())
		require.NoError(t, err)

		ran := false
		tm.TransactionValue(ctx).AfterCommit(func() { ran = true })

		require.NoError(t, gormTransaction(t, tm, ctx).Commit())
		assert.True(t, ran)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("DoesNotRunCallbacksWhenTheCommitFails", func(t *testing.T) {
		tm, _, mock := newMockedTransactionManager(t)
		commitErr := errors.New("commit failed")
		mock.ExpectBegin()
		mock.ExpectCommit().WillReturnError(commitErr)
		ctx, err := tm.WithNewTransactionValue(context.Background())
		require.NoError(t, err)
		tx := gormTransaction(t, tm, ctx)

		ran := false
		tx.AfterCommit(func() { ran = true })

		require.ErrorIs(t, tx.Commit(), commitErr)
		assert.False(t, ran)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("DoesNotRunCallbacksAfterARollback", func(t *testing.T) {
		tm, _, mock := newMockedTransactionManager(t)
		mock.ExpectBegin()
		mock.ExpectRollback()
		ctx, err := tm.WithNewTransactionValue(context.Background())
		require.NoError(t, err)
		tx := gormTransaction(t, tm, ctx)

		ran := false
		tx.AfterCommit(func() { ran = true })

		require.NoError(t, tx.Rollback())
		assert.False(t, ran)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}
