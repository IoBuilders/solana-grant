package solana

import (
	"strconv"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
)

// maxEnumVariants is the most variants a Borsh enum can have: its
// discriminant is a single u8.
const maxEnumVariants = 256

// EnumParameterDefinition declares a Rust/Anchor enum field whose variants
// may carry data, matching an IDL `defined` type of kind "enum". Borsh: a
// 1-byte variant index followed by that variant's fields, so the encoded
// size depends on the variant.
//
// Variants[i] holds the fields of the variant with index i, in declaration
// order; a unit variant has no fields. There is no decoded enum type: the
// value decodes to a parameter.StructParameter whose first field is
// the variant index (UINT, 8 bits) and whose remaining fields are the
// variant's own.
type EnumParameterDefinition struct {
	filter.ParameterDefinitionBase

	Variants [][]filter.ParameterDefinition
}

func NewEnumParameterDefinition(position int, variants [][]filter.ParameterDefinition) (EnumParameterDefinition, error) {
	base, err := filter.NewParameterDefinitionBase(position)
	if err != nil {
		return EnumParameterDefinition{}, err
	}
	if len(variants) == 0 {
		return EnumParameterDefinition{}, domainerrors.NewEmptyFieldError("Variants", "EnumParameterDefinition")
	}
	if len(variants) > maxEnumVariants {
		return EnumParameterDefinition{}, domainerrors.NewInvalidFieldError("Variants", "EnumParameterDefinition", "must have at most "+strconv.Itoa(maxEnumVariants)+" variants")
	}
	for _, fields := range variants {
		for _, field := range fields {
			if field == nil {
				return EnumParameterDefinition{}, domainerrors.NewEmptyFieldError("Variants", "EnumParameterDefinition")
			}
		}
		if err := filter.ValidateNoDuplicatePositions(fields, "EnumParameterDefinition"); err != nil {
			return EnumParameterDefinition{}, err
		}
	}
	return EnumParameterDefinition{ParameterDefinitionBase: base, Variants: variants}, nil
}

func (d EnumParameterDefinition) Type() parameter.Type {
	return parameter.TypeStruct
}

var _ filter.ParameterDefinition = EnumParameterDefinition{}
