package filter

import "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"

// StringParameterDefinition declares a UTF-8 string-typed field, whose
// encoding carries its own length — no further decode metadata needed.
type StringParameterDefinition struct {
	ParameterDefinitionBase
}

func NewStringParameterDefinition(position int) (StringParameterDefinition, error) {
	base, err := NewParameterDefinitionBase(position)
	if err != nil {
		return StringParameterDefinition{}, err
	}
	return StringParameterDefinition{ParameterDefinitionBase: base}, nil
}

func (d StringParameterDefinition) Type() parameter.Type {
	return parameter.TypeString
}

var _ ParameterDefinition = StringParameterDefinition{}
