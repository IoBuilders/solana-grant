package filter

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/persistence-gorm/infrastructure/db"
	"gorm.io/gorm"

	appstore "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/store"
	domainfilter "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/persistence-gorm/infrastructure"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/persistence-gorm/infrastructure/filter/persistence"
)

// FilterStore persists filter definitions (e.g. those built out of an
// EventFilter's DynamicFilters) into the same tables GormFilterSourceProvider
// reads them from.
type FilterStore struct {
	infrastructure.BaseStore[domainfilter.Filter]
}

func NewGormFilterStore(db *gorm.DB, tm *db.GormTransactionManager) *FilterStore {
	return &FilterStore{
		BaseStore: infrastructure.NewBaseStore[domainfilter.Filter](db, tm),
	}
}

// Save inserts data unless a filter with its ID is already stored, in which
// case it does nothing (see SaveAll).
func (s *FilterStore) Save(ctx context.Context, data domainfilter.Filter) error {
	return s.SaveAll(ctx, []domainfilter.Filter{data})
}

// SaveAll inserts every filter in data in a single transaction, skipping
// those whose ID is already stored: built filters get deterministic IDs, so
// saving the same one again must neither duplicate nor rewrite it. Any
// failure rolls the whole transaction back, so either every filter in data
// ends up stored or none of the new ones does.
func (s *FilterStore) SaveAll(ctx context.Context, data []domainfilter.Filter) error {
	if len(data) == 0 {
		return nil
	}
	// Map everything up front, so an unsupported filter fails before any
	// write is attempted.
	records := make([]filterRecord, 0, len(data))
	for _, f := range data {
		record, err := toFilterRecord(f)
		if err != nil {
			return fmt.Errorf("gorm filter store: %w", err)
		}
		records = append(records, record)
	}

	err := s.DB(ctx).Transaction(func(tx *gorm.DB) error {
		for _, record := range records {
			if err := record.insertIfAbsent(tx); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("gorm filter store: %w", err)
	}
	return nil
}

// filterRecord is a filter's persistence model, ready to insert: model
// names its table, and record is the row (with its associations) to create.
type filterRecord struct {
	id     uuid.UUID
	model  any
	record any
}

func toFilterRecord(data domainfilter.Filter) (filterRecord, error) {
	switch f := data.(type) {
	case *domainfilter.EventFilter:
		p := filterpersistence.FromEventFilterDomain(*f)
		return filterRecord{id: f.ID(), model: &filterpersistence.EventFilter{}, record: &p}, nil
	case *domainfilter.TransactionFilter:
		p := filterpersistence.FromTransactionFilterDomain(*f)
		return filterRecord{id: f.ID(), model: &filterpersistence.TransactionFilter{}, record: &p}, nil
	default:
		return filterRecord{}, fmt.Errorf("unsupported filter type %T", data)
	}
}

// insertIfAbsent creates r, together with its associations, unless a row
// with its ID already exists in its table.
func (r filterRecord) insertIfAbsent(tx *gorm.DB) error {
	var count int64
	if err := tx.Model(r.model).Where("id = ?", r.id).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	return tx.Create(r.record).Error
}

var _ appstore.FilterStore = (*FilterStore)(nil)
