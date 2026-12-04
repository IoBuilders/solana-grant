package filter

import (
	"github.com/google/uuid"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
)

// DynamicTransactionFilter is a template for a TransactionFilter.
// ValuePositions are the positions of the contract event parameters holding
// the built filter's Value entries, in order. Since those parameters carry
// addresses, IdentifierType must be ADDRESSES: no other identifier type
// matches an address on Solana (see TransactionFilter.Matches).
type DynamicTransactionFilter struct {
	dynamicFilter
	IdentifierType IdentifierType
	ValuePositions []int
	Statuses       []TransactionStatus
}

func NewDynamicTransactionFilter(
	name Name,
	identifierType IdentifierType,
	valuePositions []int,
	statuses []TransactionStatus,
) (*DynamicTransactionFilter, error) {
	if len(statuses) == 0 {
		statuses = AllTransactionStatuses()
	}
	normalizedStatuses := make([]TransactionStatus, len(statuses))
	copy(normalizedStatuses, statuses)

	normalizedValuePositions := make([]int, len(valuePositions))
	copy(normalizedValuePositions, valuePositions)

	f := &DynamicTransactionFilter{
		dynamicFilter:  dynamicFilter{name: name, filterType: FilterTypeTransaction},
		IdentifierType: identifierType,
		ValuePositions: normalizedValuePositions,
		Statuses:       normalizedStatuses,
	}
	if err := f.validate(); err != nil {
		return nil, err
	}
	return f, nil
}

func (f *DynamicTransactionFilter) validate() error {
	if err := f.dynamicFilter.validate(); err != nil {
		return err
	}
	if f.IdentifierType != IdentifierTypeAddresses {
		return domainerrors.NewInvalidFieldError(
			"IdentifierType", "DynamicTransactionFilter",
			"unsupported identifier type "+f.IdentifierType.String()+": only ADDRESSES is supported",
		)
	}
	if len(f.ValuePositions) == 0 {
		return domainerrors.NewEmptyFieldError("ValuePositions", "DynamicTransactionFilter")
	}
	for _, position := range f.ValuePositions {
		if position < 0 {
			return domainerrors.NewInvalidFieldError("ValuePositions", "DynamicTransactionFilter", "must not be negative")
		}
	}
	for _, status := range f.Statuses {
		if !status.IsValid() {
			return domainerrors.NewInvalidFieldError(
				"Statuses", "DynamicTransactionFilter", "unsupported status "+status.String(),
			)
		}
	}
	return nil
}

// MapToFilter builds the TransactionFilter this template describes for a
// contract event carrying parameters, matched by the parent filter parentID.
// Its ID is derived from the resolved values, in ValuePositions order.
func (f *DynamicTransactionFilter) MapToFilter(
	parentID, nodeID uuid.UUID,
	parameters []parameter.ContractEventParameter,
) (Filter, error) {
	values := make([]string, 0, len(f.ValuePositions))
	for _, position := range f.ValuePositions {
		address, err := ResolveAddress(parameters, position)
		if err != nil {
			return nil, err
		}
		values = append(values, address)
	}
	id, err := dynamicFilterID(parentID, f.name, values...)
	if err != nil {
		return nil, err
	}
	return NewTransactionFilter(id, f.name, nodeID, f.IdentifierType, values, f.Statuses)
}

var _ DynamicFilter = (*DynamicTransactionFilter)(nil)
