package eventstorepersistence

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type EventConsumer struct {
	ID           uuid.UUID `gorm:"column:id;type:uuid;primaryKey"`
	Type         string    `gorm:"type:varchar(500);not null"`
	Status       string    `gorm:"type:varchar(10);not null;index"`
	EventStoreID uuid.UUID `gorm:"column:event_store_id;type:uuid;not null"`
	EventStore   EventStore
	ErrorDetails *string   `gorm:"type:varchar(5000)"`
	CreatedAt    time.Time `gorm:"not null"`
	UpdatedAt    time.Time `gorm:"not null"`
}

func (m *EventConsumer) BeforeCreate(*gorm.DB) error {
	if m.ID == uuid.Nil {
		m.ID = uuid.New()
	}
	return nil
}
