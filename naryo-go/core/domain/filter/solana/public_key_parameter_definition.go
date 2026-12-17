package solana

import (
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
)

// PublicKeyParameterDefinition declares an account-address-typed field
// (Anchor's pubkey/publicKey IDL type) — a fixed 32-byte value, base58
// encoded on decode, no further decode metadata needed.
type PublicKeyParameterDefinition struct {
	filter.ParameterDefinitionBase
}

func NewPublicKeyParameterDefinition(position int) (PublicKeyParameterDefinition, error) {
	base, err := filter.NewParameterDefinitionBase(position)
	if err != nil {
		return PublicKeyParameterDefinition{}, err
	}
	return PublicKeyParameterDefinition{ParameterDefinitionBase: base}, nil
}

func (d PublicKeyParameterDefinition) Type() parameter.Type {
	return parameter.TypePublicKey
}

var _ filter.ParameterDefinition = PublicKeyParameterDefinition{}
