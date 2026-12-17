package parameter

import "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"

// BytesFixedParameter is a fixed-length byte array argument, shared by every
// chain, e.g. Anchor's [u8; N] IDL arrays, the EVM ABI's bytes1 to bytes32,
// or a 32-byte hash.
type BytesFixedParameter struct {
	parameterBase
	value []byte

	ByteLength int
}

func NewBytesFixedParameter(position int, value []byte, byteLength int) (BytesFixedParameter, error) {
	base, err := newParameterBase(position)
	if err != nil {
		return BytesFixedParameter{}, err
	}
	if byteLength < 1 {
		return BytesFixedParameter{}, domainerrors.NewInvalidFieldError("ByteLength", "BytesFixedParameter", "must be at least 1")
	}
	if len(value) != byteLength {
		return BytesFixedParameter{}, domainerrors.NewInvalidFieldError("Value", "BytesFixedParameter", "length does not match ByteLength")
	}
	return BytesFixedParameter{parameterBase: base, value: value, ByteLength: byteLength}, nil
}

func (p BytesFixedParameter) Type() Type {
	return TypeBytesFixed
}

func (p BytesFixedParameter) Value() any {
	return p.value
}

var _ ContractEventParameter = BytesFixedParameter{}
