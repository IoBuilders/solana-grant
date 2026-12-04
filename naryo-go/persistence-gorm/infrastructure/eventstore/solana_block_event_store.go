package eventstore

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/persistence-gorm/infrastructure/db"
	"gorm.io/gorm"

	appstore "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/store"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/persistence-gorm/infrastructure"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/persistence-gorm/infrastructure/eventstore/persistence"
)

// blockEventUniqueIndex is the natural key of a stored block event: a node
// stores each blockhash once.
const blockEventUniqueIndex = "idx_solana_block_events_node_blockhash"

type SolanaBlockEventStore struct {
	infrastructure.BaseStore[event.SolanaBlockEvent]
}

func NewSolanaBlockEventStore(db *gorm.DB, tm *db.GormTransactionManager) *SolanaBlockEventStore {
	return &SolanaBlockEventStore{
		BaseStore: infrastructure.NewBaseStore[event.SolanaBlockEvent](db, tm),
	}
}

func (s *SolanaBlockEventStore) Save(ctx context.Context, data event.SolanaBlockEvent) error {
	p, err := eventstorepersistence.FromSolanaBlockEventDomain(data)
	if err != nil {
		return fmt.Errorf("gorm solana block event store: %w", err)
	}
	if err := s.DB(ctx).Session(&gorm.Session{FullSaveAssociations: true}).Save(&p).Error; err != nil {
		if isUniqueViolation(err, blockEventUniqueIndex) {
			err = domainerrors.NewEntityAlreadyExistsError("SolanaBlockEvent", fmt.Sprintf("node %s and blockhash %s", p.NodeID, p.Blockhash))
		}
		return fmt.Errorf("gorm solana block event store: %w", err)
	}

	return nil
}

func (s *SolanaBlockEventStore) GetLatest(ctx context.Context, nodeID uuid.UUID) (uint64, error) {
	var latestBlock eventstorepersistence.SolanaBlockEvent
	if err := s.DB(ctx).
		Where("node_id = ?", nodeID).
		Order("slot DESC").First(&latestBlock).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return 0, nil
		}
		return 0, err
	}
	return latestBlock.Slot, nil
}

var _ appstore.BlockEventStore[event.SolanaBlockEvent] = (*SolanaBlockEventStore)(nil)
