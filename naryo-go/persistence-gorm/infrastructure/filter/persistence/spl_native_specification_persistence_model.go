package filterpersistence

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type SplNativeSpecification struct {
	ID          uuid.UUID `gorm:"column:id;type:uuid;primaryKey"`
	Instruction string    `gorm:"type:varchar(50);not null"`
	MintAddress *string   `gorm:"type:varchar(64)"`
	FilterID    uuid.UUID `gorm:"column:filter_id;type:uuid;not null;uniqueIndex:idx_spl_native_specifications_filter_id"`
	CreatedAt   time.Time `gorm:"not null"`
	UpdatedAt   time.Time `gorm:"not null"`
}

func (m *SplNativeSpecification) BeforeCreate(*gorm.DB) error {
	if m.ID == uuid.Nil {
		m.ID = uuid.New()
	}
	return nil
}
