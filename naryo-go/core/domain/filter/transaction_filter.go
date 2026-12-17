package filter

import (
	"slices"
	"strings"

	"github.com/google/uuid"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
)

// TransactionFilter matches transactions rather than events: it selects a
// transaction by IdentifierType/Value and narrows to a set of statuses.
// Unlike an EventFilter it carries no Specification or
// SyncState, which is why the two kinds are modeled separately.
type TransactionFilter struct {
	filter
	IdentifierType IdentifierType
	Value          []string
	Statuses       []TransactionStatus
}

func NewTransactionFilter(
	id uuid.UUID,
	name Name,
	nodeID uuid.UUID,
	identifierType IdentifierType,
	value []string,
	statuses []TransactionStatus,
) (*TransactionFilter, error) {
	if len(statuses) == 0 {
		statuses = AllTransactionStatuses()
	}
	normalizedStatuses := make([]TransactionStatus, len(statuses))
	copy(normalizedStatuses, statuses)

	normalizedValue := make([]string, len(value))
	copy(normalizedValue, value)

	f := &TransactionFilter{
		filter:         filter{id: id, name: name, nodeID: nodeID, filterType: FilterTypeTransaction},
		IdentifierType: identifierType,
		Value:          normalizedValue,
		Statuses:       normalizedStatuses,
	}
	if err := f.Validate(); err != nil {
		return nil, err
	}
	return f, nil
}

func (f *TransactionFilter) Validate() error {
	if err := f.filter.validate(); err != nil {
		return err
	}
	if !f.IdentifierType.IsValid() {
		return domainerrors.NewInvalidFieldError(
			"IdentifierType", "TransactionFilter", "unsupported identifier type "+f.IdentifierType.String(),
		)
	}
	if len(f.Value) == 0 {
		return domainerrors.NewEmptyFieldError("Value", "TransactionFilter")
	}
	for _, v := range f.Value {
		if strings.TrimSpace(v) == "" {
			return domainerrors.NewInvalidFieldError("Value", "TransactionFilter", "blank entry")
		}
	}
	if len(f.Statuses) == 0 {
		return domainerrors.NewEmptyFieldError("Statuses", "TransactionFilter")
	}
	for _, status := range f.Statuses {
		if !status.IsValid() {
			return domainerrors.NewInvalidFieldError(
				"Statuses", "TransactionFilter", "unsupported status "+status.String(),
			)
		}
	}
	return nil
}

func (f *TransactionFilter) Addresses() []string {
	return f.Value
}

// Matches reports whether tx satisfies this filter's Statuses and
// IdentifierType/Value.
//   - Statuses: tx's outcome (SUCCESS, or FAILED if tx.HasError()) must be
//     one of Statuses.
//   - IdentifierTypeHash matches if tx.Id() equals any one of Value's
//     entries.
//   - IdentifierTypeAddresses matches if every one of Value's entries is
//     present in tx's account list (Solana-only: tx must be a
//     SolanaTransaction).
//   - IdentifierTypeFromAddress / IdentifierTypeToAddress match if tx's
//     sender / recipient equals any one of Value's entries, ignoring case
//     since EVM hex addresses are case-insensitive (EVM-only: tx must be an
//     EvmTransaction; a contract creation has no recipient and never
//     matches IdentifierTypeToAddress).
//   - IdentifierTypeIdentityID has no mapping yet and never matches.
func (f *TransactionFilter) Matches(tx event.BlockTransaction) bool {
	if !slices.Contains(f.Statuses, statusOf(tx.HasError())) {
		return false
	}
	switch f.IdentifierType {
	case IdentifierTypeHash:
		return containsString(f.Value, tx.Id())
	case IdentifierTypeAddresses:
		solanaTx, ok := tx.(event.SolanaTransaction)
		if !ok {
			return false
		}
		return allContained(f.Value, solanaTx.Accounts())
	case IdentifierTypeFromAddress:
		evmTx, ok := tx.(event.EvmTransaction)
		if !ok {
			return false
		}
		return containsAddress(f.Value, evmTx.From())
	case IdentifierTypeToAddress:
		evmTx, ok := tx.(event.EvmTransaction)
		if !ok || evmTx.To() == nil {
			return false
		}
		return containsAddress(f.Value, *evmTx.To())
	case IdentifierTypeIdentityID:
		return false
	default:
		return false
	}
}

// containsString reports whether target is present in values.
func containsString(values []string, target string) bool {
	for _, v := range values {
		if v == target {
			return true
		}
	}
	return false
}

// containsAddress reports whether address is present in values, ignoring
// case: an EVM hex address only differs in case by its EIP-55 checksum.
func containsAddress(values []string, address string) bool {
	for _, v := range values {
		if strings.EqualFold(v, address) {
			return true
		}
	}
	return false
}

// allContained reports whether every entry in values is present in accounts.
func allContained(values, accounts []string) bool {
	for _, v := range values {
		if !containsString(accounts, v) {
			return false
		}
	}
	return true
}
