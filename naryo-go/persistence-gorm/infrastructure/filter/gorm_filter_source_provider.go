package filter

import (
	"context"
	"fmt"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/descriptor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/sourceprovider"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/persistence-gorm/infrastructure/filter/persistence"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/persistence-gorm/infrastructure/persistence"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type GormFilterSourceProvider struct {
	db *gorm.DB
}

func NewGormFilterSourceProvider(db *gorm.DB) *GormFilterSourceProvider {
	return &GormFilterSourceProvider{db: db}
}

func (sp *GormFilterSourceProvider) Load(ctx context.Context) ([]descriptor.Filter, error) {
	var transactionFilters []filterpersistence.TransactionFilter
	result := sp.db.WithContext(ctx).Find(&transactionFilters)
	if result.Error != nil {
		return nil, fmt.Errorf("failed to retrieve transaction filters: %w", result.Error)
	}

	var eventFilters []filterpersistence.EventFilter
	result = sp.db.WithContext(ctx).
		Preload(clause.Associations, func(db *gorm.DB) *gorm.DB {
			return commonpersistence.RecursivePreload(db, 5)
		}).Find(&eventFilters)
	if result.Error != nil {
		return nil, fmt.Errorf("failed to retrieve event filters: %w", result.Error)
	}

	filters := make([]descriptor.Filter, 0, len(transactionFilters)+len(eventFilters))
	for _, transactionFilter := range transactionFilters {
		filters = append(filters, transactionFilter)
	}
	for _, eventFilter := range eventFilters {
		filters = append(filters, eventFilter)
	}

	return filters, nil
}

// Priority of the source provider
func (sp *GormFilterSourceProvider) Priority() int {
	return 0
}

var _ sourceprovider.FilterSourceProvider = (*GormFilterSourceProvider)(nil)
