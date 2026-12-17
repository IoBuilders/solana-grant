package parameter

import "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"

// ArrayParameter is a homogeneous list argument, shared by every chain: it
// covers Anchor's fixed-size arrays ([T; N]) and dynamic vectors (Vec<T>),
// and the EVM ABI's T[N] and T[]. An empty (but non-nil) value is a valid,
// legitimately-decoded empty Vec<T> — only a nil value is rejected.
type ArrayParameter struct {
	parameterBase
	value []ContractEventParameter
}

func NewArrayParameter(position int, value []ContractEventParameter) (ArrayParameter, error) {
	base, err := newParameterBase(position)
	if err != nil {
		return ArrayParameter{}, err
	}
	if value == nil {
		return ArrayParameter{}, domainerrors.NewEmptyFieldError("Value", "ArrayParameter")
	}
	return ArrayParameter{parameterBase: base, value: value}, nil
}

func (p ArrayParameter) Type() Type {
	return TypeArray
}

func (p ArrayParameter) Value() any {
	return p.value
}

var _ ContractEventParameter = ArrayParameter{}
