package filterpersistence

import (
	"time"

	"github.com/google/uuid"
)

type Filter struct {
	ID        uuid.UUID `gorm:"column:id;type:uuid;primaryKey"`
	Name      string    `gorm:"type:varchar(100);not null"`
	NodeID    uuid.UUID `gorm:"column:node_id;type:uuid;not null"`
	CreatedAt time.Time `gorm:"not null"`
	UpdatedAt time.Time `gorm:"not null"`
}
