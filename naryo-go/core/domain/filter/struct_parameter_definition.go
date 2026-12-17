package filter

import (
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
)

// StructParameterDefinition declares a composite field (e.g. an Anchor
// `defined` type or an ABI tuple). Fields are purely positional (no field
// names), matching parameter.StructParameter's own shape on the
// decoded-output side.
type StructParameterDefinition struct {
	ParameterDefinitionBase

	Fields []ParameterDefinition
}

func NewStructParameterDefinition(position int, fields []ParameterDefinition) (StructParameterDefinition, error) {
	base, err := NewParameterDefinitionBase(position)
	if err != nil {
		return StructParameterDefinition{}, err
	}
	if len(fields) == 0 {
		return StructParameterDefinition{}, domainerrors.NewEmptyFieldError("Fields", "StructParameterDefinition")
	}
	if err := ValidateNoDuplicatePositions(fields, "StructParameterDefinition"); err != nil {
		return StructParameterDefinition{}, err
	}
	return StructParameterDefinition{ParameterDefinitionBase: base, Fields: fields}, nil
}

func (d StructParameterDefinition) Type() parameter.Type {
	return parameter.TypeStruct
}

var _ ParameterDefinition = StructParameterDefinition{}
