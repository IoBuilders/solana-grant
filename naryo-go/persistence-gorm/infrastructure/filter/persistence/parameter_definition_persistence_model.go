package filterpersistence

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type ParameterDefinition struct {
	ID                    uuid.UUID  `gorm:"column:id;type:uuid;primaryKey"`
	AnchorSpecificationID *uuid.UUID `gorm:"column:anchor_specification_id;type:uuid"` // Only main parameter definitions in AnchorSpecification will have this id
	Type                  string     `gorm:"type:varchar(20);not null"`
	Position              int        `gorm:"not null"`
	Length                *int       // for arrays or length/size parameters

	// Inner and OuterId is for arrays and optional parameters
	OuterID *uuid.UUID           `gorm:"column:outer_id;type:uuid;uniqueIndex:idx_parameter_definitions_outer_id"`
	Inner   *ParameterDefinition `gorm:"foreignKey:OuterID;constraint:OnDelete:CASCADE"`

	// ParentParameterDefinitionID and Fields is for complex struct types. Field rows will have ParentParameterDefinitionID, and parent will have Fields
	ParentParameterDefinitionID *uuid.UUID            `gorm:"column:parent_parameter_definition_id;type:uuid"`
	Fields                      []ParameterDefinition `gorm:"foreignKey:ParentParameterDefinitionID;constraint:OnDelete:CASCADE"`

	CreatedAt time.Time `gorm:"not null"`
	UpdatedAt time.Time `gorm:"not null"`
}

func (m *ParameterDefinition) BeforeCreate(*gorm.DB) error {
	if m.ID == uuid.Nil {
		m.ID = uuid.New()
	}
	return nil
}
