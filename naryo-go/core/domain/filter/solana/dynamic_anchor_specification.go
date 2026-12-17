package solana

import (
	"strings"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
)

// DynamicAnchorSpecification is what a DynamicEventFilter builds an
// AnchorSpecification from. It describes the event like an
// AnchorSpecification does (source, name, parameters) but has no
// AccountAddress: that is read at AccountAddressPosition, in the contract
// event that matched the parent filter, when the specification is built.
//
// AddressParameterPosition is not a position in that parent event: it is
// copied as is to the built AnchorSpecification, where it names the parameter
// of the event the built filter itself matches that must equal AccountAddress.
// It therefore requires AccountAddressPosition: without it the built
// specification would have no AccountAddress to compare against.
type DynamicAnchorSpecification struct {
	Source                   AnchorSource
	AccountAddressPosition   *int
	AddressParameterPosition *int
	Parameters               []filter.ParameterDefinition
	eventName                string
}

func NewDynamicAnchorSpecification(
	source AnchorSource,
	accountAddressPosition *int,
	addressParameterPosition *int,
	eventName string,
	parameters []filter.ParameterDefinition,
) (DynamicAnchorSpecification, error) {
	if !source.IsValid() {
		return DynamicAnchorSpecification{}, domainerrors.NewInvalidFieldError(
			"Source", "DynamicAnchorSpecification", "unsupported source "+source.String(),
		)
	}
	if accountAddressPosition != nil && *accountAddressPosition < 0 {
		return DynamicAnchorSpecification{}, domainerrors.NewInvalidFieldError(
			"AccountAddressPosition", "DynamicAnchorSpecification", "must not be negative",
		)
	}
	if strings.TrimSpace(eventName) == "" {
		return DynamicAnchorSpecification{}, domainerrors.NewEmptyFieldError("EventName", "DynamicAnchorSpecification")
	}
	if err := filter.ValidateNoDuplicatePositions(parameters, "DynamicAnchorSpecification"); err != nil {
		return DynamicAnchorSpecification{}, err
	}
	if addressParameterPosition != nil && accountAddressPosition == nil {
		return DynamicAnchorSpecification{}, domainerrors.NewInvalidFieldError(
			"AddressParameterPosition", "DynamicAnchorSpecification", "requires AccountAddressPosition",
		)
	}
	if err := validateAddressParameterPosition(addressParameterPosition, parameters); err != nil {
		return DynamicAnchorSpecification{}, err
	}
	return DynamicAnchorSpecification{
		Source:                   source,
		AccountAddressPosition:   accountAddressPosition,
		AddressParameterPosition: addressParameterPosition,
		Parameters:               parameters,
		eventName:                eventName,
	}, nil
}

func (s DynamicAnchorSpecification) Strategy() filter.Strategy {
	return StrategyAnchor
}

// SupportsGlobalScope reports whether a filter using this specification may
// have GLOBAL scope. GLOBAL scope is not supported, as for the AnchorSpecification it builds.
func (s DynamicAnchorSpecification) SupportsGlobalScope() bool {
	return false
}

// EventName returns the name of the Anchor event or instruction the built
// specification decodes.
func (s DynamicAnchorSpecification) EventName() string {
	return s.eventName
}

func (s DynamicAnchorSpecification) AddressPosition() *int {
	return s.AccountAddressPosition
}

// Build returns an AnchorSpecification whose AccountAddress is address, or
// no AccountAddress when address is nil. The result shares no state with the
// template.
func (s DynamicAnchorSpecification) Build(address *string) (filter.Specification, error) {
	var accountAddress *string
	if address != nil {
		value := *address
		accountAddress = &value
	}
	var addressParameterPosition *int
	if s.AddressParameterPosition != nil {
		position := *s.AddressParameterPosition
		addressParameterPosition = &position
	}
	parameters := make([]filter.ParameterDefinition, len(s.Parameters))
	copy(parameters, s.Parameters)
	specification, err := NewAnchorSpecification(
		s.Source, accountAddress, addressParameterPosition, s.eventName, parameters,
	)
	if err != nil {
		return nil, err
	}
	return specification, nil
}

var _ filter.DynamicSpecification = DynamicAnchorSpecification{}
