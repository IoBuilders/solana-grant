package filterpersistence

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type AnchorSpecification struct {
	ID                       uuid.UUID             `gorm:"column:id;type:uuid;primaryKey"`
	Source                   string                `gorm:"type:varchar(20);not null"`
	AccountAddress           *string               `gorm:"type:varchar(64);"`
	AddressParameterPosition *int                  `gorm:"column:address_parameter_position"`
	EventName                string                `gorm:"type:varchar(150)"`
	Parameters               []ParameterDefinition `gorm:"foreignKey:AnchorSpecificationID;constraint:OnDelete:CASCADE"`
	FilterID                 uuid.UUID             `gorm:"column:filter_id;type:uuid;not null;uniqueIndex:idx_anchor_specifications_filter_id"`
	CreatedAt                time.Time             `gorm:"not null"`
	UpdatedAt                time.Time             `gorm:"not null"`
}

func (m *AnchorSpecification) BeforeCreate(*gorm.DB) error {
	if m.ID == uuid.Nil {
		m.ID = uuid.New()
	}
	return nil
}
