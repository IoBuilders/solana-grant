package eventstore

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	appstore "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/store"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/eventstore"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/persistence-gorm/infrastructure"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/persistence-gorm/infrastructure/db"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/persistence-gorm/infrastructure/eventstore/persistence"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type EventStoreStore struct {
	infrastructure.BaseStore[eventstore.EventStore]
}

func NewEventStoreStore(db *gorm.DB, tm *db.GormTransactionManager) *EventStoreStore {
	return &EventStoreStore{
		BaseStore: infrastructure.NewBaseStore[eventstore.EventStore](db, tm),
	}
}

// Save upserts the event and its consumers in a single statement chain: the
// event row is inserted first (only updated_at is touched on conflict, so it
// stays immutable once stored), then FullSaveAssociations upserts every
// consumer by its ID, so saving the same event again never duplicates
// consumers.
func (s *EventStoreStore) Save(ctx context.Context, data eventstore.EventStore) error {
	p, err := eventstorepersistence.FromEventStoreDomain(data)
	if err != nil {
		return fmt.Errorf("gorm event store store: %w", err)
	}
	if err := s.DB(ctx).
		Session(&gorm.Session{FullSaveAssociations: true}).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "id"}},
			DoUpdates: clause.AssignmentColumns([]string{"updated_at"}),
		}).
		Create(&p).Error; err != nil {
		return fmt.Errorf("gorm event store store: %w", err)
	}
	return nil
}

// Get returns the event stored under eventID together with its consumers, or
// a domainerrors.ErrNotFound error when there is none.
func (s *EventStoreStore) Get(ctx context.Context, eventID uuid.UUID) (eventstore.EventStore, error) {
	var eventStore eventstorepersistence.EventStore
	if err := s.DB(ctx).Preload("EventConsumers").Where("id = ?", eventID).First(&eventStore).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return eventstore.EventStore{}, domainerrors.NewEntityNotFoundError("EventStore", eventID)
		}
		return eventstore.EventStore{}, fmt.Errorf("gorm event store store: %w", err)
	}
	eventStoreDomain, err := eventstorepersistence.ToEventStoreDomain(eventStore, true)
	if err != nil {
		return eventstore.EventStore{}, fmt.Errorf("gorm event store store: %w", err)
	}
	return eventStoreDomain, nil
}

// SaveEventConsumer upserts only consumer's own row, by its ID: every column
// but id and created_at is overwritten on conflict. The event it belongs to is
// not written, so the event must already be stored.
func (s *EventStoreStore) SaveEventConsumer(ctx context.Context, consumer eventstore.EventConsumer) error {
	if consumer.EventStore.ID == uuid.Nil {
		return domainerrors.NewEmptyFieldError("EventStore.ID", "EventConsumer")
	}
	p, err := eventstorepersistence.FromEventConsumerDomain(consumer)
	if err != nil {
		return fmt.Errorf("gorm event store store: %w", err)
	}
	if err := s.DB(ctx).
		Omit(clause.Associations).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "id"}},
			DoUpdates: clause.AssignmentColumns([]string{"type", "status", "event_store_id", "error_details", "updated_at"}),
		}).
		Create(&p).Error; err != nil {
		return fmt.Errorf("gorm event store store: %w", err)
	}
	return nil
}

func (s *EventStoreStore) ClaimPendingEvents(ctx context.Context, limit int) ([]eventstore.EventStore, error) {
	var eventStores []eventstorepersistence.EventStore

	err := s.DB(ctx).Transaction(func(tx *gorm.DB) error {
		var consumers []eventstorepersistence.EventConsumer

		if err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("status = ?", eventstore.Pending).
			Order("created_at ASC").
			Limit(limit).
			Find(&consumers).Error; err != nil {
			return err
		}

		if len(consumers) == 0 {
			return nil
		}

		consumerIDs := make([]uuid.UUID, len(consumers))
		eventStoreIDs := make([]uuid.UUID, 0, len(consumers))
		seenStores := make(map[uuid.UUID]bool)

		for i, c := range consumers {
			consumerIDs[i] = c.ID
			if !seenStores[c.EventStoreID] {
				eventStoreIDs = append(eventStoreIDs, c.EventStoreID)
				seenStores[c.EventStoreID] = true
			}
		}

		if err := tx.Model(&eventstorepersistence.EventConsumer{}).
			Where("id IN ?", consumerIDs).
			Update("status", eventstore.Processing).Error; err != nil {
			return err
		}

		if err := tx.Preload("EventConsumers", "id IN ?", consumerIDs).
			Where("id IN ?", eventStoreIDs).
			Find(&eventStores).Error; err != nil {
			return err
		}

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("gorm event store store: %w", err)
	}

	domainEventStores := make([]eventstore.EventStore, 0, len(eventStores))
	for _, eventStore := range eventStores {
		domainEventStore, err := eventstorepersistence.ToEventStoreDomain(eventStore, true)
		if err != nil {
			return nil, fmt.Errorf("gorm event store store: %w", err)
		}
		domainEventStores = append(domainEventStores, domainEventStore)
	}
	return domainEventStores, nil
}

func (s *EventStoreStore) UpdateStuckEventConsumers(ctx context.Context, cutoff time.Time) (int64, error) {
	var affected int64

	err := s.DB(ctx).Transaction(func(tx *gorm.DB) error {
		var ids []uuid.UUID

		if err := tx.
			Model(&eventstorepersistence.EventConsumer{}).
			Select("id").
			Where("status = ? AND updated_at <= ?", eventstore.Processing, cutoff).
			Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Find(&ids).
			Error; err != nil {
			return err
		}

		if len(ids) == 0 {
			return nil
		}

		res := tx.
			Model(&eventstorepersistence.EventConsumer{}).
			Where("id IN ?", ids).
			Updates(map[string]any{
				"status":     eventstore.Pending,
				"updated_at": time.Now(),
			})
		if res.Error != nil {
			return res.Error
		}

		affected = res.RowsAffected
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("gorm event store store: %w", err)
	}
	return affected, nil
}

var _ appstore.EventStoreStore = (*EventStoreStore)(nil)
