package evm

import (
	"strings"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
)

// DynamicSoliditySpecification is what a DynamicEventFilter builds a
// SoliditySpecification from. It describes the event like a
// SoliditySpecification does (name, parameters). A SoliditySpecification
// carries no address, so AddressPosition is always nil and Build is always
// given a nil address: a template restricted to a contract read from the
// parent's event sets DynamicEventFilter.ContractAddressPosition instead.
type DynamicSoliditySpecification struct {
	Parameters []filter.ParameterDefinition
	eventName  string
}

func NewDynamicSoliditySpecification(
	eventName string,
	parameters []filter.ParameterDefinition,
) (DynamicSoliditySpecification, error) {
	if strings.TrimSpace(eventName) == "" {
		return DynamicSoliditySpecification{}, domainerrors.NewEmptyFieldError("EventName", "DynamicSoliditySpecification")
	}
	if err := filter.ValidateNoDuplicatePositions(parameters, "DynamicSoliditySpecification"); err != nil {
		return DynamicSoliditySpecification{}, err
	}
	return DynamicSoliditySpecification{Parameters: parameters, eventName: eventName}, nil
}

func (s DynamicSoliditySpecification) Strategy() filter.Strategy {
	return StrategySolidity
}

// SupportsGlobalScope reports whether a filter using this specification may
// have GLOBAL scope. GLOBAL scope is supported, as for the SoliditySpecification it builds.
func (s DynamicSoliditySpecification) SupportsGlobalScope() bool {
	return true
}

// EventName returns the name of the Solidity event the built specification
// matches.
func (s DynamicSoliditySpecification) EventName() string {
	return s.eventName
}

// AddressPosition returns nil: the built SoliditySpecification has no address
// to read from the parent's contract event.
func (s DynamicSoliditySpecification) AddressPosition() *int {
	return nil
}

// Build returns a SoliditySpecification with the template's event name and
// parameters. address is ignored: it is always nil, since AddressPosition is.
// The result shares no state with the template.
func (s DynamicSoliditySpecification) Build(_ *string) (filter.Specification, error) {
	parameters := make([]filter.ParameterDefinition, len(s.Parameters))
	copy(parameters, s.Parameters)
	specification, err := NewSoliditySpecification(s.eventName, parameters)
	if err != nil {
		return nil, err
	}
	return specification, nil
}

var _ filter.DynamicSpecification = DynamicSoliditySpecification{}
