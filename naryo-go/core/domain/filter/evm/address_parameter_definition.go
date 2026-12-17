package evm

import (
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
)

// AddressParameterDefinition declares an account-address-typed field (the
// ABI's address type) — a 20-byte value, left-padded to a 32-byte ABI word,
// hex encoded on decode, no further decode metadata needed.
type AddressParameterDefinition struct {
	filter.ParameterDefinitionBase
}

func NewAddressParameterDefinition(position int) (AddressParameterDefinition, error) {
	base, err := filter.NewParameterDefinitionBase(position)
	if err != nil {
		return AddressParameterDefinition{}, err
	}
	return AddressParameterDefinition{ParameterDefinitionBase: base}, nil
}

func (d AddressParameterDefinition) Type() parameter.Type {
	return parameter.TypeAddress
}

var _ filter.ParameterDefinition = AddressParameterDefinition{}
