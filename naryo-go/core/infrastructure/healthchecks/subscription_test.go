//go:build test

package corehealthchecks

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/observability/health"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/store"
)

// fakeLatestBlockStore is a hand-written test double for
// store.LatestBlockStore (core/app/store). Get returns the configured values
// and records which node it was asked about.
type fakeLatestBlockStore struct {
	slot      uint64
	updatedAt time.Time
	err       error

	requestedNodeIDs []uuid.UUID
}

func (s *fakeLatestBlockStore) Save(context.Context, event.Event) error { return nil }

func (s *fakeLatestBlockStore) Supports(store.Type, reflect.Type) bool { return false }

func (s *fakeLatestBlockStore) Advance(context.Context, uuid.UUID, uint64) error { return nil }

func (s *fakeLatestBlockStore) Get(_ context.Context, nodeID uuid.UUID) (uint64, time.Time, error) {
	s.requestedNodeIDs = append(s.requestedNodeIDs, nodeID)
	if s.err != nil {
		return 0, time.Time{}, s.err
	}
	return s.slot, s.updatedAt, nil
}

func TestSubscriptionChecker_Name(t *testing.T) {
	checker := NewSubscriptionChecker("subscription-node-1", uuid.New(), time.Minute, &fakeLatestBlockStore{})

	assert.Equal(t, "subscription-node-1", checker.Name())
}

func TestSubscriptionChecker_Check(t *testing.T) {
	t.Run("UpWhenUpdatedWithinThreshold", func(t *testing.T) {
		latestBlockStore := &fakeLatestBlockStore{slot: 42, updatedAt: time.Now().Add(-10 * time.Second)}
		checker := NewSubscriptionChecker("subscription", uuid.New(), time.Minute, latestBlockStore)

		result := checker.Check(context.Background())

		assert.Equal(t, health.StatusUp, result.Status)
		assert.Empty(t, result.Error)
		assert.NotEmpty(t, result.ResponseTime)
	})

	t.Run("DownWhenUpdateExceedsThreshold", func(t *testing.T) {
		latestBlockStore := &fakeLatestBlockStore{slot: 42, updatedAt: time.Now().Add(-5 * time.Minute)}
		checker := NewSubscriptionChecker("subscription", uuid.New(), time.Minute, latestBlockStore)

		result := checker.Check(context.Background())

		assert.Equal(t, health.StatusDown, result.Status)
		assert.Contains(t, result.Error, "block/slot not updated for 5m0")
		assert.Contains(t, result.Error, "exceeds threshold of 1m0s")
		assert.NotEmpty(t, result.ResponseTime)
	})

	t.Run("DownWhenNoLatestBlockExists", func(t *testing.T) {
		// The store's "no row" answer: zero slot and zero time.
		checker := NewSubscriptionChecker("subscription", uuid.New(), time.Minute, &fakeLatestBlockStore{})

		result := checker.Check(context.Background())

		assert.Equal(t, health.StatusDown, result.Status)
		assert.Equal(t, "latest block/slot does not exist", result.Error)
		assert.NotEmpty(t, result.ResponseTime)
	})

	t.Run("UpWhenSlotIsZeroButRowExists", func(t *testing.T) {
		// Only zero slot AND zero time means "no row"; a recent update of
		// slot 0 is still a live checkpoint.
		latestBlockStore := &fakeLatestBlockStore{slot: 0, updatedAt: time.Now()}
		checker := NewSubscriptionChecker("subscription", uuid.New(), time.Minute, latestBlockStore)

		result := checker.Check(context.Background())

		assert.Equal(t, health.StatusUp, result.Status)
	})

	t.Run("DownWhenStoreFails", func(t *testing.T) {
		latestBlockStore := &fakeLatestBlockStore{err: errors.New("connection reset")}
		checker := NewSubscriptionChecker("subscription", uuid.New(), time.Minute, latestBlockStore)

		result := checker.Check(context.Background())

		assert.Equal(t, health.StatusDown, result.Status)
		assert.Equal(t, "failed to get latest block/slot: connection reset", result.Error)
		assert.NotEmpty(t, result.ResponseTime)
	})

	t.Run("QueriesConfiguredNode", func(t *testing.T) {
		nodeID := uuid.New()
		latestBlockStore := &fakeLatestBlockStore{slot: 42, updatedAt: time.Now()}
		checker := NewSubscriptionChecker("subscription", nodeID, time.Minute, latestBlockStore)

		checker.Check(context.Background())

		assert.Equal(t, []uuid.UUID{nodeID}, latestBlockStore.requestedNodeIDs)
	})
}
