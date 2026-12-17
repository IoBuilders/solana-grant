package filter

import (
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
)

// BytesFixedParameterDefinition declares a fixed-length byte array field
// (e.g. Anchor's [u8; N] or the ABI's bytes1 ... bytes32) — exactly
// ByteLength raw bytes.
type BytesFixedParameterDefinition struct {
	ParameterDefinitionBase

	ByteLength int
}

func NewBytesFixedParameterDefinition(position, byteLength int) (BytesFixedParameterDefinition, error) {
	base, err := NewParameterDefinitionBase(position)
	if err != nil {
		return BytesFixedParameterDefinition{}, err
	}
	if byteLength < 1 {
		return BytesFixedParameterDefinition{}, domainerrors.NewInvalidFieldError("ByteLength", "BytesFixedParameterDefinition", "must be at least 1")
	}
	return BytesFixedParameterDefinition{ParameterDefinitionBase: base, ByteLength: byteLength}, nil
}

func (d BytesFixedParameterDefinition) Type() parameter.Type {
	return parameter.TypeBytesFixed
}

var _ ParameterDefinition = BytesFixedParameterDefinition{}
