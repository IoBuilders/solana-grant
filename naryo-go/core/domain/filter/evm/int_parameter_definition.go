package evm

import (
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
)

// IntParameterDefinition declares a signed-integer-typed field (the ABI's
// int8 ... int256 types). BitSize drives how many bytes of the 32-byte,
// big-endian, two's-complement ABI word a decoder must keep.
type IntParameterDefinition struct {
	filter.ParameterDefinitionBase

	BitSize int
}

func NewIntParameterDefinition(position, bitSize int) (IntParameterDefinition, error) {
	base, err := filter.NewParameterDefinitionBase(position)
	if err != nil {
		return IntParameterDefinition{}, err
	}
	if !isValidIntegerBitSize(bitSize) {
		return IntParameterDefinition{}, domainerrors.NewInvalidFieldError("BitSize", "IntParameterDefinition", "must be a multiple of 8 between 8 and 256")
	}
	return IntParameterDefinition{ParameterDefinitionBase: base, BitSize: bitSize}, nil
}

func (d IntParameterDefinition) Type() parameter.Type {
	return parameter.TypeInt
}

var _ filter.ParameterDefinition = IntParameterDefinition{}
