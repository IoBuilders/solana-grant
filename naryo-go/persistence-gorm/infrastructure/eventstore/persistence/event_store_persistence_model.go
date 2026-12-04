package eventstorepersistence

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

type EventStore struct {
	ID              uuid.UUID       `gorm:"column:id;type:uuid;primaryKey"`
	Type            string          `gorm:"type:varchar(500);not null"`
	Payload         json.RawMessage `gorm:"type:json;not null"`
	EventConsumers  []EventConsumer `gorm:"foreignKey:EventStoreID"`
	TraceParent     string          `gorm:"type:varchar(55);not null"`
	PublicationType string          `gorm:"type:varchar(10);not null;default:MEMORY"`
	CreatedAt       time.Time       `gorm:"not null"`
	UpdatedAt       time.Time       `gorm:"not null"`
}
