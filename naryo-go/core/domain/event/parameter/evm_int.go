package parameter

import (
	"math/big"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

// EvmIntParameter is the EVM implementation of a signed integer argument
// (the ABI's int8 to int256).
type EvmIntParameter struct {
	parameterBase
	value *big.Int

	BitSize int
}

func NewEvmIntParameter(position int, value *big.Int, bitSize int) (EvmIntParameter, error) {
	base, err := newParameterBase(position)
	if err != nil {
		return EvmIntParameter{}, err
	}
	if value == nil {
		return EvmIntParameter{}, domainerrors.NewEmptyFieldError("Value", "EvmIntParameter")
	}
	if !isValidEvmIntegerBitSize(bitSize) {
		return EvmIntParameter{}, domainerrors.NewInvalidFieldError("BitSize", "EvmIntParameter", "must be a multiple of 8 from 8 to 256")
	}
	return EvmIntParameter{parameterBase: base, value: value, BitSize: bitSize}, nil
}

func (p EvmIntParameter) Type() Type {
	return TypeInt
}

func (p EvmIntParameter) Value() any {
	return p.value
}

var _ ContractEventParameter = EvmIntParameter{}
