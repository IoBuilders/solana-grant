package filter

import "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"

// ParameterDefinitionBase holds the fields and validation common to every
// ParameterDefinition implementation. It is exported so the chain-specific
// subpackages (filter/solana, filter/evm) can embed it in their own
// definitions; build it only through NewParameterDefinitionBase.
type ParameterDefinitionBase struct {
	position int
}

func NewParameterDefinitionBase(position int) (ParameterDefinitionBase, error) {
	if position < 0 {
		return ParameterDefinitionBase{}, domainerrors.NewInvalidFieldError("Position", "ParameterDefinition", "must be non-negative")
	}
	return ParameterDefinitionBase{position: position}, nil
}

func (b ParameterDefinitionBase) Position() int {
	return b.position
}

// ValidateNoDuplicatePositions reports an error if any two definitions in
// defs share a Position — used both for a specification's top-level
// Parameters and for a StructParameterDefinition's own Fields.
func ValidateNoDuplicatePositions(defs []ParameterDefinition, entity string) error {
	seen := make(map[int]bool, len(defs))
	for _, d := range defs {
		if seen[d.Position()] {
			return domainerrors.NewInvalidFieldError("Parameters", entity, "duplicate position in parameter definitions")
		}
		seen[d.Position()] = true
	}
	return nil
}
