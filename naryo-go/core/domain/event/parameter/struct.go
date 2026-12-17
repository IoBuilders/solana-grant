package parameter

import "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"

// StructParameter is a composite argument, shared by every chain: a
// `defined` type in the emitting program's Anchor IDL, or an EVM ABI tuple.
type StructParameter struct {
	parameterBase
	value []ContractEventParameter
}

func NewStructParameter(position int, value []ContractEventParameter) (StructParameter, error) {
	base, err := newParameterBase(position)
	if err != nil {
		return StructParameter{}, err
	}
	if len(value) == 0 {
		return StructParameter{}, domainerrors.NewEmptyFieldError("Value", "StructParameter")
	}
	return StructParameter{parameterBase: base, value: value}, nil
}

func (p StructParameter) Type() Type {
	return TypeStruct
}

func (p StructParameter) Value() any {
	return p.value
}

var _ ContractEventParameter = StructParameter{}
