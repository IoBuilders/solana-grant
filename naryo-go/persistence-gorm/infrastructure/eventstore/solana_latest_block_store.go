package eventstore

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/logging"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/observability/metrics"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/persistence-gorm/infrastructure/db"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	appstore "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/store"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/persistence-gorm/infrastructure"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/persistence-gorm/infrastructure/eventstore/persistence"
)

type SolanaLatestBlockStore struct {
	infrastructure.BaseStore[event.Event]
	metricsRegistry *metrics.Registry
}

func NewSolanaLatestBlockStore(db *gorm.DB, tm *db.GormTransactionManager, metricsRegistry *metrics.Registry) *SolanaLatestBlockStore {
	return &SolanaLatestBlockStore{
		BaseStore:       infrastructure.NewBaseStore[event.Event](db, tm),
		metricsRegistry: metricsRegistry,
	}
}

func (s *SolanaLatestBlockStore) Save(ctx context.Context, data event.Event) error {
	p, err := eventstorepersistence.FromSolanaLatestBlockDomain(data)
	if err != nil {
		return fmt.Errorf("gorm solana latest block store: %w", err)
	}
	if err := s.DB(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "node_id"}}, UpdateAll: true}).Create(&p).Error; err != nil {
		return fmt.Errorf("gorm solana latest block store: %w", err)
	}

	return nil
}

func (s *SolanaLatestBlockStore) Advance(ctx context.Context, nodeID uuid.UUID, slot uint64) error {
	p := eventstorepersistence.SolanaLatestBlock{NodeID: nodeID, Slot: slot}
	onConflict := clause.OnConflict{
		Columns: []clause.Column{{Name: "node_id"}},
		DoUpdates: clause.Assignments(map[string]any{
			"slot":       gorm.Expr("excluded.slot"),
			"updated_at": gorm.Expr("excluded.updated_at"),
		}),
		Where: clause.Where{Exprs: []clause.Expression{
			gorm.Expr("excluded.slot > solana_latest_blocks.slot"),
		}},
	}
	res := s.DB(ctx).Clauses(onConflict).Create(&p)
	if err := res.Error; err != nil {
		return fmt.Errorf("gorm solana latest block store: %w", err)
	}
	if res.RowsAffected > 0 {
		s.registerMetric(ctx, nodeID, p.UpdatedAt)
	}
	return nil
}

func (s *SolanaLatestBlockStore) Get(ctx context.Context, nodeID uuid.UUID) (uint64, time.Time, error) {
	var latestBlock eventstorepersistence.SolanaLatestBlock
	if err := s.DB(ctx).Where("node_id = ?", nodeID).Take(&latestBlock).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return 0, time.Time{}, nil
		}
		return 0, time.Time{}, fmt.Errorf("gorm solana latest block store: %w", err)
	}
	return latestBlock.Slot, latestBlock.UpdatedAt, nil
}

func (s *SolanaLatestBlockStore) registerMetric(ctx context.Context, nodeID uuid.UUID, updatedAt time.Time) {
	if s.metricsRegistry != nil {
		histogram, registryErr := s.metricsRegistry.GetGauge(metrics.LastSlotUpdateMetricGauge)
		if registryErr != nil {
			logging.WarnWithCtx(ctx, "failed to get metric", "metricName", metrics.LastSlotUpdateMetricGauge, "error", registryErr)
		} else {
			ts := float64(updatedAt.UnixNano()) / 1e9
			attrs := metric.WithAttributes(
				attribute.String(metrics.NodeIDAttr, nodeID.String()),
			)
			histogram.Record(ctx, ts, attrs)
		}
	}
}

var _ appstore.LatestBlockStore = (*SolanaLatestBlockStore)(nil)
