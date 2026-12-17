package evm

import (
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
)

// UintParameterDefinition declares a unsigned-integer-typed field (the ABI's
// uint8 ... uint256 types). BitSize drives how many bytes of the 32-byte,
// big-endian ABI word a decoder must keep.
type UintParameterDefinition struct {
	filter.ParameterDefinitionBase

	BitSize int
}

func NewUintParameterDefinition(position, bitSize int) (UintParameterDefinition, error) {
	base, err := filter.NewParameterDefinitionBase(position)
	if err != nil {
		return UintParameterDefinition{}, err
	}
	if !isValidIntegerBitSize(bitSize) {
		return UintParameterDefinition{}, domainerrors.NewInvalidFieldError("BitSize", "UintParameterDefinition", "must be a multiple of 8 between 8 and 256")
	}
	return UintParameterDefinition{ParameterDefinitionBase: base, BitSize: bitSize}, nil
}

func (d UintParameterDefinition) Type() parameter.Type {
	return parameter.TypeUint
}

var _ filter.ParameterDefinition = UintParameterDefinition{}
