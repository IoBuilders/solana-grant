package parameter

import "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"

// BytesParameter is a dynamically-sized byte array argument, shared by
// every chain (Anchor's and the EVM ABI's bytes).
type BytesParameter struct {
	parameterBase
	value []byte
}

func NewBytesParameter(position int, value []byte) (BytesParameter, error) {
	base, err := newParameterBase(position)
	if err != nil {
		return BytesParameter{}, err
	}
	if value == nil {
		return BytesParameter{}, domainerrors.NewEmptyFieldError("Value", "BytesParameter")
	}
	return BytesParameter{parameterBase: base, value: value}, nil
}

func (p BytesParameter) Type() Type {
	return TypeBytes
}

func (p BytesParameter) Value() any {
	return p.value
}

var _ ContractEventParameter = BytesParameter{}
