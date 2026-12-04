package corehealthchecks

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/observability/health"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/store"
)

type SubscriptionChecker struct {
	name             string
	nodeID           uuid.UUID
	threshold        time.Duration
	latestBlockStore store.LatestBlockStore
}

func NewSubscriptionChecker(name string, nodeID uuid.UUID, threshold time.Duration, latestBlockStore store.LatestBlockStore) *SubscriptionChecker {
	return &SubscriptionChecker{
		name:             name,
		nodeID:           nodeID,
		threshold:        threshold,
		latestBlockStore: latestBlockStore,
	}
}

func (s SubscriptionChecker) Name() string {
	return s.name
}

func (s SubscriptionChecker) Check(ctx context.Context) health.CheckResult {
	start := time.Now()
	latest, updatedAt, err := s.latestBlockStore.Get(ctx, s.nodeID)
	if err != nil {
		return health.NewDownCheckResult(fmt.Errorf("failed to get latest block/slot: %w", err), start)
	}
	if latest == 0 && updatedAt.IsZero() {
		return health.NewDownCheckResult(fmt.Errorf("latest block/slot does not exist"), start)
	}
	t := time.Since(updatedAt)
	if t > s.threshold {
		return health.NewDownCheckResult(fmt.Errorf("block/slot not updated for %s, exceeds threshold of %s", t.Round(10*time.Microsecond).String(), s.threshold.String()), start)
	}
	return health.NewUpCheckResult(start)
}

var _ health.Checker = (*SubscriptionChecker)(nil)
