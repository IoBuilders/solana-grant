package parameter

// BoolParameter is a boolean argument, shared by every chain (Anchor's and
// the EVM ABI's bool).
type BoolParameter struct {
	parameterBase
	value bool
}

func NewBoolParameter(position int, value bool) (BoolParameter, error) {
	base, err := newParameterBase(position)
	if err != nil {
		return BoolParameter{}, err
	}
	return BoolParameter{parameterBase: base, value: value}, nil
}

func (p BoolParameter) Type() Type {
	return TypeBool
}

func (p BoolParameter) Value() any {
	return p.value
}

var _ ContractEventParameter = BoolParameter{}
