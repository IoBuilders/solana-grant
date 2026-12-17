package filter

import (
	"sort"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
)

// ParameterDefinition declares the expected shape — type, decode-relevant
// metadata, and position — of one ordered field of a contract event or
// instruction. Each parameter.Type has exactly one concrete implementation per
// chain, mirroring parameter.ContractEventParameter's own family on the
// decoded-output side. The chain-agnostic ones (ArrayParameterDefinition,
// BoolParameterDefinition, ...) live in this package; the chain-specific ones
// in filter/solana and filter/evm. The exception is TypeStruct, also reported
// by solana.EnumParameterDefinition: use a type switch, not Type(), to tell it
// from StructParameterDefinition.
type ParameterDefinition interface {
	Type() parameter.Type
	Position() int
}

// ParametersMatch reports whether params agree with defs in count and, once
// both are ordered by Position, in Type. Any other attribute only drives
// decoding and is not compared, mirroring how Java Naryo's own matching never
// consulted it either.
func ParametersMatch(defs []ParameterDefinition, params []parameter.ContractEventParameter) bool {
	if len(defs) != len(params) {
		return false
	}

	sortedDefs := make([]ParameterDefinition, len(defs))
	copy(sortedDefs, defs)
	sort.Slice(sortedDefs, func(i, j int) bool { return sortedDefs[i].Position() < sortedDefs[j].Position() })

	sortedParams := make([]parameter.ContractEventParameter, len(params))
	copy(sortedParams, params)
	sort.Slice(sortedParams, func(i, j int) bool { return sortedParams[i].Position() < sortedParams[j].Position() })

	for i := range sortedDefs {
		if sortedDefs[i].Type() != sortedParams[i].Type() {
			return false
		}
	}
	return true
}
