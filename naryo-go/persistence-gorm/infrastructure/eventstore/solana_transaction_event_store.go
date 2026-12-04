package eventstore

import (
	"context"
	"fmt"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/persistence-gorm/infrastructure/db"
	"gorm.io/gorm"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/store"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/persistence-gorm/infrastructure"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/persistence-gorm/infrastructure/eventstore/persistence"
)

// transactionEventUniqueIndex is the natural key of a stored transaction event:
// a node stores each transaction once.
const transactionEventUniqueIndex = "idx_solana_transaction_events_node_transaction"

type SolanaTransactionEventStore struct {
	infrastructure.BaseStore[event.SolanaTransactionEvent]
}

func NewSolanaTransactionEventStore(db *gorm.DB, tm *db.GormTransactionManager) *SolanaTransactionEventStore {
	return &SolanaTransactionEventStore{
		BaseStore: infrastructure.NewBaseStore[event.SolanaTransactionEvent](db, tm),
	}
}

func (s *SolanaTransactionEventStore) Save(ctx context.Context, data event.SolanaTransactionEvent) error {
	p, err := eventstorepersistence.FromSolanaTransactionEventDomain(data)
	if err != nil {
		return fmt.Errorf("gorm solana transaction event store: %w", err)
	}
	if err := s.DB(ctx).Session(&gorm.Session{FullSaveAssociations: true}).Save(&p).Error; err != nil {
		if isUniqueViolation(err, transactionEventUniqueIndex) {
			err = domainerrors.NewEntityAlreadyExistsError("SolanaTransactionEvent", fmt.Sprintf("node %s and signature %s", p.NodeID, p.TransactionID))
		}
		return fmt.Errorf("gorm solana transaction event store: %w", err)
	}

	return nil
}

var _ store.TransactionEventStore[event.SolanaTransactionEvent] = (*SolanaTransactionEventStore)(nil)
