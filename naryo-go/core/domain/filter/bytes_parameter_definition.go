package filter

import "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"

// BytesParameterDefinition declares a dynamically-sized byte array field,
// whose encoding carries its own length — no further decode metadata needed.
type BytesParameterDefinition struct {
	ParameterDefinitionBase
}

func NewBytesParameterDefinition(position int) (BytesParameterDefinition, error) {
	base, err := NewParameterDefinitionBase(position)
	if err != nil {
		return BytesParameterDefinition{}, err
	}
	return BytesParameterDefinition{ParameterDefinitionBase: base}, nil
}

func (d BytesParameterDefinition) Type() parameter.Type {
	return parameter.TypeBytes
}

var _ ParameterDefinition = BytesParameterDefinition{}
