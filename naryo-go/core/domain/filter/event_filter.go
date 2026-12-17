package filter

import (
	"slices"
	"strings"

	"github.com/google/uuid"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
)

// EventFilter matches a Node's ingested events: its identity and name, the
// scope and contract it targets, the chain-specific Specification used to
// match, and its synchronization progress. It does not constrain the
// commitment level: that is configured once on the Node. ContractAddress is nil for GLOBAL scope, where no single
// contract is targeted, and GLOBAL scope is only allowed when the
// Specification supports it (Specification.SupportsGlobalScope). DynamicFilters are the templates that build new
// filters out of the contract events this filter matches.
type EventFilter struct {
	filter
	Scope           Scope
	ContractAddress *string
	Specification   Specification
	SyncState       *SyncState

	dynamicFilters []DynamicFilter
}

func NewEventFilter(
	id uuid.UUID,
	name Name,
	nodeID uuid.UUID,
	scope Scope,
	contractAddress *string,
	specification Specification,
	syncState *SyncState,
	dynamicFilters []DynamicFilter,
) (*EventFilter, error) {
	normalizedDynamicFilters := make([]DynamicFilter, len(dynamicFilters))
	copy(normalizedDynamicFilters, dynamicFilters)

	f := &EventFilter{
		filter:          filter{id: id, name: name, nodeID: nodeID, filterType: FilterTypeEvent},
		Scope:           scope,
		ContractAddress: contractAddress,
		Specification:   specification,
		SyncState:       syncState,
		dynamicFilters:  normalizedDynamicFilters,
	}
	if err := f.Validate(); err != nil {
		return nil, err
	}
	return f, nil
}

func (f *EventFilter) Validate() error {
	if err := f.filter.validate(); err != nil {
		return err
	}
	if !f.Scope.IsValid() {
		return domainerrors.NewInvalidFieldError("Scope", "EventFilter", "unsupported scope "+f.Scope.String())
	}
	if f.Specification == nil {
		return domainerrors.NewEmptyFieldError("Specification", "EventFilter")
	}
	if err := f.validateScope(); err != nil {
		return err
	}
	for _, dynamicFilter := range f.dynamicFilters {
		if dynamicFilter == nil {
			return domainerrors.NewInvalidFieldError("DynamicFilters", "EventFilter", "nil entry")
		}
	}
	if f.SyncState != nil {
		return f.validateSyncState()
	}
	return nil
}

// DynamicFilters returns the templates that build new filters out of the
// contract events this filter matches. It returns a copy, so callers can't
// bypass the constructor's validation by mutating the slice.
func (f *EventFilter) DynamicFilters() []DynamicFilter {
	dynamicFilters := make([]DynamicFilter, len(f.dynamicFilters))
	copy(dynamicFilters, f.dynamicFilters)
	return dynamicFilters
}

func (f *EventFilter) Addresses() []string {
	var addresses []string
	if f.ContractAddress != nil {
		addresses = append(addresses, *f.ContractAddress)
	}
	addresses = slices.Concat(addresses, f.Specification.Addresses())

	return addresses
}

// Matches reports whether e satisfies this filter's Specification.
func (f *EventFilter) Matches(e event.ContractEvent) bool {
	return f.Specification.Matches(e)
}

func (f *EventFilter) validateScope() error {
	hasContractAddress := f.ContractAddress != nil && strings.TrimSpace(*f.ContractAddress) != ""
	switch f.Scope {
	case ScopeContract:
		if !hasContractAddress {
			return domainerrors.NewEmptyFieldError("ContractAddress", "EventFilter")
		}
	case ScopeGlobal:
		if !f.Specification.SupportsGlobalScope() {
			return domainerrors.NewInvalidFieldError(
				"Scope", "EventFilter", "GLOBAL scope is not supported by strategy "+f.Specification.Strategy().String(),
			)
		}
		if hasContractAddress {
			return domainerrors.NewInvalidFieldError("ContractAddress", "EventFilter", "must be empty for GLOBAL scope")
		}
	}
	return nil
}

func (f *EventFilter) validateSyncState() error {
	if f.SyncState.FilterID != f.id {
		return domainerrors.NewInvalidFieldError("SyncState", "EventFilter", "sync state does not belong to this filter")
	}
	if !f.SyncState.Status.IsValid() {
		return domainerrors.NewInvalidFieldError("SyncState", "EventFilter", "unsupported status "+f.SyncState.Status.String())
	}
	return nil
}
