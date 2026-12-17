package filter

import (
	"strconv"
	"strings"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
)

// ResolveAddress returns the address carried by the parameter at the
// 0-based position among params, as a DynamicFilter does to turn a matched
// contract event into a concrete Filter. Only PUBLIC_KEY, ADDRESS and STRING
// parameters with a non-blank string value can carry an address.
func ResolveAddress(params []parameter.ContractEventParameter, position int) (string, error) {
	if position < 0 {
		return "", domainerrors.NewInvalidFieldError("Position", "DynamicFilter", "must not be negative")
	}
	for _, p := range params {
		if p.Position() != position {
			continue
		}
		if p.Type() != parameter.TypePublicKey && p.Type() != parameter.TypeAddress && p.Type() != parameter.TypeString {
			return "", domainerrors.NewInvalidFieldError(
				"Position", "DynamicFilter",
				"parameter at position "+strconv.Itoa(position)+" is "+p.Type().String()+", not an address",
			)
		}
		address, ok := p.Value().(string)
		if !ok || strings.TrimSpace(address) == "" {
			return "", domainerrors.NewInvalidFieldError(
				"Position", "DynamicFilter", "parameter at position "+strconv.Itoa(position)+" carries no address",
			)
		}
		return address, nil
	}
	return "", domainerrors.NewInvalidFieldError(
		"Position", "DynamicFilter", "no parameter at position "+strconv.Itoa(position),
	)
}
