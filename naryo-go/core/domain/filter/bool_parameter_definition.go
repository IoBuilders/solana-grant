package filter

import "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"

// BoolParameterDefinition declares a boolean-typed field — no further decode
// metadata needed.
type BoolParameterDefinition struct {
	ParameterDefinitionBase
}

func NewBoolParameterDefinition(position int) (BoolParameterDefinition, error) {
	base, err := NewParameterDefinitionBase(position)
	if err != nil {
		return BoolParameterDefinition{}, err
	}
	return BoolParameterDefinition{ParameterDefinitionBase: base}, nil
}

func (d BoolParameterDefinition) Type() parameter.Type {
	return parameter.TypeBool
}

var _ ParameterDefinition = BoolParameterDefinition{}
