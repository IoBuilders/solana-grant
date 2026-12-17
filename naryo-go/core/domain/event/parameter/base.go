package parameter

import "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"

// parameterBase holds the fields and validation common to every
// ContractEventParameter implementation.
type parameterBase struct {
	position int
}

func newParameterBase(position int) (parameterBase, error) {
	if position < 0 {
		return parameterBase{}, domainerrors.NewInvalidFieldError("Position", "ContractEventParameter", "must be non-negative")
	}
	return parameterBase{position: position}, nil
}

func (b parameterBase) Position() int {
	return b.position
}
