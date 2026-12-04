package solana

import (
	"sort"
	"strconv"
	"strings"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
)

// AnchorSpecification matches an Anchor program event or instruction by its
// 8-byte discriminator (derived from EventName) and the ordered layout of the
// parameters that follow it. The Source declares where that discriminator is
// read from on-chain since the decoding route differs per source.
// A specification with no Parameters matches a payload that carries only a
// discriminator.
type AnchorSpecification struct {
	Source AnchorSource
	// AccountAddress restricts matches to events/instructions touching this
	// specific account; nil matches regardless of account (see
	// blockprocessor.matchesAccountAddress). A non-nil value must not be
	// blank — that's the caller stating an address and getting it wrong.
	AccountAddress *string
	// AddressParameterPosition, when set, makes AccountAddress restrict
	// matches by the event's own content instead: the decoded parameter at
	// this 0-based position must equal AccountAddress, and the instruction's
	// accounts are no longer inspected. It is what an event emitted through
	// EMIT_CPI needs, since the inner instruction carrying it holds only the
	// program's event authority, not the accounts of the instruction that
	// emitted it. It must name a PUBLIC_KEY or STRING parameter, and it
	// requires AccountAddress: without an address it would restrict nothing.
	AddressParameterPosition *int
	Parameters               []ParameterDefinition

	eventName string
}

func NewAnchorSpecification(
	source AnchorSource,
	accountAddress *string,
	addressParameterPosition *int,
	eventName string,
	parameters []ParameterDefinition,
) (AnchorSpecification, error) {
	if !source.IsValid() {
		return AnchorSpecification{}, domainerrors.NewInvalidFieldError(
			"Source", "AnchorSpecification", "unsupported source "+source.String(),
		)
	}
	if accountAddress != nil && strings.TrimSpace(*accountAddress) == "" {
		return AnchorSpecification{}, domainerrors.NewEmptyFieldError("AccountAddress", "AnchorSpecification")
	}
	if strings.TrimSpace(eventName) == "" {
		return AnchorSpecification{}, domainerrors.NewEmptyFieldError("EventName", "AnchorSpecification")
	}
	if err := validateNoDuplicatePositions(parameters, "AnchorSpecification"); err != nil {
		return AnchorSpecification{}, err
	}
	if addressParameterPosition != nil && accountAddress == nil {
		return AnchorSpecification{}, domainerrors.NewInvalidFieldError(
			"AddressParameterPosition", "AnchorSpecification", "requires AccountAddress",
		)
	}
	if err := validateAddressParameterPosition(addressParameterPosition, parameters); err != nil {
		return AnchorSpecification{}, err
	}
	return AnchorSpecification{
		Source:                   source,
		AccountAddress:           accountAddress,
		AddressParameterPosition: addressParameterPosition,
		Parameters:               parameters,
		eventName:                eventName,
	}, nil
}

// validateAddressParameterPosition checks that a set position is not
// negative and names a parameter definition able to carry an address:
// anything else could never match, so it is rejected up front instead of
// silently dropping every event.
func validateAddressParameterPosition(position *int, parameters []ParameterDefinition) error {
	if position == nil {
		return nil
	}
	if *position < 0 {
		return domainerrors.NewInvalidFieldError("AddressParameterPosition", "AnchorSpecification", "must not be negative")
	}
	for _, definition := range parameters {
		if definition.Position() != *position {
			continue
		}
		if definition.Type() != parameter.TypePublicKey && definition.Type() != parameter.TypeString {
			return domainerrors.NewInvalidFieldError(
				"AddressParameterPosition", "AnchorSpecification",
				"parameter at position "+strconv.Itoa(*position)+" is "+definition.Type().String()+", not an address",
			)
		}
		return nil
	}
	return domainerrors.NewInvalidFieldError(
		"AddressParameterPosition", "AnchorSpecification",
		"no parameter definition at position "+strconv.Itoa(*position),
	)
}

func (s AnchorSpecification) Strategy() filter.Strategy {
	return StrategyAnchor
}

func (s AnchorSpecification) EventName() string {
	return s.eventName
}

// Matches reports whether e was emitted by this specification's event: its
// name matches, and its decoded parameters agree in count, order and type
// with Parameters. Parameter Indexed/Position ordering beyond Type is not
// otherwise inspected, mirroring how Java Naryo's own matching never
// consulted those attributes either — they exist only to drive decoding.
func (s AnchorSpecification) Matches(e event.ContractEvent) bool {
	if s.eventName != e.EventName() {
		return false
	}
	return parametersMatch(s.Parameters, e.Parameters())
}

func (s AnchorSpecification) Addresses() []string {
	if s.AccountAddress != nil {
		return []string{*s.AccountAddress}
	}
	return nil
}

func parametersMatch(defs []ParameterDefinition, params []parameter.ContractEventParameter) bool {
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

var _ filter.Specification = AnchorSpecification{}
