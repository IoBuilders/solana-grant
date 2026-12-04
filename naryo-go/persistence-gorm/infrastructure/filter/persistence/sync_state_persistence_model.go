package filterpersistence

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type SyncState struct {
	ID                uuid.UUID `gorm:"column:id;type:uuid;primaryKey"`
	LastProcessedSlot uint64    `gorm:"not null"`
	Status            string    `gorm:"type:varchar(20)"`
	FilterID          uuid.UUID `gorm:"column:filter_id;type:uuid;not null;uniqueIndex:idx_sync_states_event_filter_id"`
	CreatedAt         time.Time `gorm:"not null"`
	UpdatedAt         time.Time `gorm:"not null"`
}

func (m *SyncState) BeforeCreate(*gorm.DB) error {
	if m.ID == uuid.Nil {
		m.ID = uuid.New()
	}
	return nil
}
