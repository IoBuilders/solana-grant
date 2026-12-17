package filter

import (
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
)

// ArrayParameterDefinition declares a homogeneous list field whose elements
// all follow Element (e.g. Anchor's [T; N]/Vec<T> or the ABI's T[N]/T[]).
// Length is nil for a dynamically-sized list, whose encoding carries its own
// length, and non-nil for a fixed-size one of exactly *Length elements.
type ArrayParameterDefinition struct {
	ParameterDefinitionBase

	Element ParameterDefinition
	Length  *int
}

func NewArrayParameterDefinition(position int, element ParameterDefinition, length *int) (ArrayParameterDefinition, error) {
	base, err := NewParameterDefinitionBase(position)
	if err != nil {
		return ArrayParameterDefinition{}, err
	}
	if element == nil {
		return ArrayParameterDefinition{}, domainerrors.NewEmptyFieldError("Element", "ArrayParameterDefinition")
	}
	if length != nil && *length < 1 {
		return ArrayParameterDefinition{}, domainerrors.NewInvalidFieldError("Length", "ArrayParameterDefinition", "must be at least 1 when set")
	}
	return ArrayParameterDefinition{ParameterDefinitionBase: base, Element: element, Length: length}, nil
}

func (d ArrayParameterDefinition) Type() parameter.Type {
	return parameter.TypeArray
}

var _ ParameterDefinition = ArrayParameterDefinition{}
