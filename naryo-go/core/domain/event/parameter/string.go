package parameter

// StringParameter is a string argument, shared by every chain (Anchor's
// and the EVM ABI's string).
type StringParameter struct {
	parameterBase
	value string
}

func NewStringParameter(position int, value string) (StringParameter, error) {
	base, err := newParameterBase(position)
	if err != nil {
		return StringParameter{}, err
	}
	return StringParameter{parameterBase: base, value: value}, nil
}

func (p StringParameter) Type() Type {
	return TypeString
}

func (p StringParameter) Value() any {
	return p.value
}

var _ ContractEventParameter = StringParameter{}
