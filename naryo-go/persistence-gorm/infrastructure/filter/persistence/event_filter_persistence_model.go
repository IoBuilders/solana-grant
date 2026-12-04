package filterpersistence

import (
	"github.com/google/uuid"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/descriptor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
	"gorm.io/gorm"
)

type EventFilter struct {
	Filter
	Scope                  string                  `gorm:"type:varchar(20);not null"`
	ContractAddress        *string                 `gorm:"type:varchar(64)"`
	SplNativeSpecification *SplNativeSpecification `gorm:"foreignKey:FilterID;constraint:OnDelete:CASCADE"`
	AnchorSpecification    *AnchorSpecification    `gorm:"foreignKey:FilterID;constraint:OnDelete:CASCADE"`
	SyncState              *SyncState              `gorm:"foreignKey:FilterID;constraint:OnDelete:CASCADE"`
}

func (m *EventFilter) BeforeCreate(*gorm.DB) error {
	if m.ID == uuid.Nil {
		m.ID = uuid.New()
	}
	return nil
}

func (m EventFilter) Map() (filter.Filter, error) {
	return ToEventFilterDomain(m)
}

var _ descriptor.Filter = (*EventFilter)(nil)
