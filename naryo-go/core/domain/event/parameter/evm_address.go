package parameter

// EvmAddressParameter is the EVM implementation of an account address
// argument (the ABI's address type), the EVM analogue of a Solana public
// key.
type EvmAddressParameter struct {
	parameterBase
	value string
}

func NewEvmAddressParameter(position int, value string) (EvmAddressParameter, error) {
	base, err := newParameterBase(position)
	if err != nil {
		return EvmAddressParameter{}, err
	}
	return EvmAddressParameter{parameterBase: base, value: value}, nil
}

func (p EvmAddressParameter) Type() Type {
	return TypeAddress
}

func (p EvmAddressParameter) Value() any {
	return p.value
}

var _ ContractEventParameter = EvmAddressParameter{}
