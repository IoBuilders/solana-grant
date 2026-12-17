package parameter

import (
	"math/big"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

// EvmUintParameter is the EVM implementation of an unsigned integer
// argument (the ABI's uint8 to uint256).
type EvmUintParameter struct {
	parameterBase
	value *big.Int

	BitSize int
}

func NewEvmUintParameter(position int, value *big.Int, bitSize int) (EvmUintParameter, error) {
	base, err := newParameterBase(position)
	if err != nil {
		return EvmUintParameter{}, err
	}
	if value == nil {
		return EvmUintParameter{}, domainerrors.NewEmptyFieldError("Value", "EvmUintParameter")
	}
	if value.Sign() < 0 {
		return EvmUintParameter{}, domainerrors.NewInvalidFieldError("Value", "EvmUintParameter", "cannot be negative")
	}
	if !isValidEvmIntegerBitSize(bitSize) {
		return EvmUintParameter{}, domainerrors.NewInvalidFieldError("BitSize", "EvmUintParameter", "must be a multiple of 8 from 8 to 256")
	}
	return EvmUintParameter{parameterBase: base, value: value, BitSize: bitSize}, nil
}

func (p EvmUintParameter) Type() Type {
	return TypeUint
}

func (p EvmUintParameter) Value() any {
	return p.value
}

var _ ContractEventParameter = EvmUintParameter{}
