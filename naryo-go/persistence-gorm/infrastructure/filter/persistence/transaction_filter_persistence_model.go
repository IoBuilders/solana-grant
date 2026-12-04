package filterpersistence

import (
	"github.com/google/uuid"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/descriptor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
	"gorm.io/gorm"
)

type TransactionFilter struct {
	Filter
	IdentifierType string   `gorm:"type:varchar(20);not null"`
	Value          []string `gorm:"serializer:json;not null"`
	Statuses       []string `gorm:"serializer:json;not null"`
}

func (m *TransactionFilter) BeforeCreate(*gorm.DB) error {
	if m.ID == uuid.Nil {
		m.ID = uuid.New()
	}
	return nil
}

func (m TransactionFilter) Map() (filter.Filter, error) {
	return ToTransactionFilterDomain(m)
}

var _ descriptor.Filter = (*TransactionFilter)(nil)
