package solana

import (
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
)

// FloatParameterDefinition declares a floating-point-typed field (Anchor's
// f32/f64 IDL types). BitSize drives how many little-endian IEEE-754 bytes
// a decoder must read.
type FloatParameterDefinition struct {
	filter.ParameterDefinitionBase

	BitSize int
}

func NewFloatParameterDefinition(position, bitSize int) (FloatParameterDefinition, error) {
	base, err := filter.NewParameterDefinitionBase(position)
	if err != nil {
		return FloatParameterDefinition{}, err
	}
	if bitSize != 32 && bitSize != 64 {
		return FloatParameterDefinition{}, domainerrors.NewInvalidFieldError("BitSize", "FloatParameterDefinition", "must be 32 or 64")
	}
	return FloatParameterDefinition{ParameterDefinitionBase: base, BitSize: bitSize}, nil
}

func (d FloatParameterDefinition) Type() parameter.Type {
	return parameter.TypeFloat
}

var _ filter.ParameterDefinition = FloatParameterDefinition{}
