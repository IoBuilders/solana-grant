package filter

import (
	"strings"

	"github.com/google/uuid"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
)

// DynamicEventFilter is a template for an EventFilter. Its Specification is
// a DynamicSpecification: it describes the Specification the built filter
// uses, and where in the contract event to read the address that
// Specification is restricted to (DynamicSpecification.AddressPosition).
// The built filter's ContractAddress is either the template's literal
// ContractAddress or, when ContractAddressPosition is set, the address read at
// that 0-based position among the parameters of the contract event that
// matched the parent filter. A CONTRACT scope template must set exactly one of
// the two, and a GLOBAL scope template neither. GLOBAL scope is only allowed
// when the Specification supports it (DynamicSpecification.SupportsGlobalScope).
type DynamicEventFilter struct {
	dynamicFilter
	Scope                   Scope
	ContractAddress         *string
	ContractAddressPosition *int
	Specification           DynamicSpecification
}

func NewDynamicEventFilter(
	name Name,
	scope Scope,
	contractAddress *string,
	contractAddressPosition *int,
	specification DynamicSpecification,
) (*DynamicEventFilter, error) {
	f := &DynamicEventFilter{
		dynamicFilter:           dynamicFilter{name: name, filterType: FilterTypeEvent},
		Scope:                   scope,
		ContractAddress:         contractAddress,
		ContractAddressPosition: contractAddressPosition,
		Specification:           specification,
	}
	if err := f.validate(); err != nil {
		return nil, err
	}
	return f, nil
}

func (f *DynamicEventFilter) validate() error {
	if err := f.dynamicFilter.validate(); err != nil {
		return err
	}
	if !f.Scope.IsValid() {
		return domainerrors.NewInvalidFieldError("Scope", "DynamicEventFilter", "unsupported scope "+f.Scope.String())
	}
	if f.Specification == nil {
		return domainerrors.NewEmptyFieldError("Specification", "DynamicEventFilter")
	}
	if f.ContractAddressPosition != nil && *f.ContractAddressPosition < 0 {
		return domainerrors.NewInvalidFieldError(
			"ContractAddressPosition", "DynamicEventFilter", "must not be negative",
		)
	}
	switch f.Scope {
	case ScopeContract:
		if f.ContractAddress != nil && f.ContractAddressPosition != nil {
			return domainerrors.NewInvalidFieldError(
				"ContractAddress", "DynamicEventFilter", "must not be set together with ContractAddressPosition",
			)
		}
		if f.ContractAddressPosition == nil && (f.ContractAddress == nil || strings.TrimSpace(*f.ContractAddress) == "") {
			return domainerrors.NewEmptyFieldError("ContractAddress", "DynamicEventFilter")
		}
	case ScopeGlobal:
		if !f.Specification.SupportsGlobalScope() {
			return domainerrors.NewInvalidFieldError(
				"Scope", "DynamicEventFilter",
				"GLOBAL scope is not supported by strategy "+f.Specification.Strategy().String(),
			)
		}
		if f.ContractAddress != nil || f.ContractAddressPosition != nil {
			return domainerrors.NewInvalidFieldError(
				"ContractAddress", "DynamicEventFilter", "must be empty for GLOBAL scope",
			)
		}
	}
	return nil
}

// MapToFilter builds the EventFilter this template describes for a contract
// event carrying parameters, matched by the parent filter parentID. The built
// filter has no SyncState and no DynamicFilters of its own. Its ID is derived
// from the built filter's contract address (literal or read from parameters)
// and the specification address read from parameters, in that order; an unset
// one contributes an empty segment.
func (f *DynamicEventFilter) MapToFilter(
	parentID, nodeID uuid.UUID,
	parameters []parameter.ContractEventParameter,
) (Filter, error) {
	var contractAddress *string
	if f.ContractAddress != nil {
		// Copied so the built filter shares no state with the template.
		address := *f.ContractAddress
		contractAddress = &address
	} else if f.ContractAddressPosition != nil {
		address, err := ResolveAddress(parameters, *f.ContractAddressPosition)
		if err != nil {
			return nil, err
		}
		contractAddress = &address
	}
	var specificationAddress *string
	if position := f.Specification.AddressPosition(); position != nil {
		address, err := ResolveAddress(parameters, *position)
		if err != nil {
			return nil, err
		}
		specificationAddress = &address
	}
	specification, err := f.Specification.Build(specificationAddress)
	if err != nil {
		return nil, err
	}
	id, err := dynamicFilterID(parentID, f.name, valueOrEmpty(contractAddress), valueOrEmpty(specificationAddress))
	if err != nil {
		return nil, err
	}
	return NewEventFilter(id, f.name, nodeID, f.Scope, contractAddress, specification, nil, nil)
}

// valueOrEmpty returns the string value (empty when value is nil).
func valueOrEmpty(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

var _ DynamicFilter = (*DynamicEventFilter)(nil)
