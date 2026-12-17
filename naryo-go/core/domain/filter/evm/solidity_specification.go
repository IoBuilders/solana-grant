package evm

import (
	"strings"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
)

// SoliditySpecification matches a Solidity contract event by its name and the
// ordered layout of its parameters. A specification with no Parameters
// matches an event that carries none.
type SoliditySpecification struct {
	Parameters []filter.ParameterDefinition

	eventName string
}

func NewSoliditySpecification(eventName string, parameters []filter.ParameterDefinition) (SoliditySpecification, error) {
	if strings.TrimSpace(eventName) == "" {
		return SoliditySpecification{}, domainerrors.NewEmptyFieldError("EventName", "SoliditySpecification")
	}
	if err := filter.ValidateNoDuplicatePositions(parameters, "SoliditySpecification"); err != nil {
		return SoliditySpecification{}, err
	}
	return SoliditySpecification{Parameters: parameters, eventName: eventName}, nil
}

func (s SoliditySpecification) Strategy() filter.Strategy {
	return StrategySolidity
}

// SupportsGlobalScope reports whether a filter using this specification may
// have GLOBAL scope. A Solidity filter may match an event from any contract, so GLOBAL scope is
// supported.
func (s SoliditySpecification) SupportsGlobalScope() bool {
	return true
}

func (s SoliditySpecification) EventName() string {
	return s.eventName
}

// Matches reports whether e was emitted by this specification's event: its
// name matches, and its decoded parameters agree in count, order and type
// with Parameters.
func (s SoliditySpecification) Matches(e event.ContractEvent) bool {
	if s.eventName != e.EventName() {
		return false
	}
	return filter.ParametersMatch(s.Parameters, e.Parameters())
}

// Addresses returns nil: a SoliditySpecification carries no address of its
// own, so it restricts nothing by address.
func (s SoliditySpecification) Addresses() []string {
	return nil
}

var _ filter.Specification = SoliditySpecification{}
