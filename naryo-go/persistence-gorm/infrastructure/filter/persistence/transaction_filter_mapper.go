package filterpersistence

import "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"

func FromTransactionFilterDomain(domain filter.TransactionFilter) TransactionFilter {
	statuses := make([]string, 0, len(domain.Statuses))
	for _, status := range domain.Statuses {
		statuses = append(statuses, string(status))
	}
	return TransactionFilter{
		Filter:         FromFilterDomain(&domain),
		IdentifierType: string(domain.IdentifierType),
		Value:          domain.Value,
		Statuses:       statuses,
	}
}

func ToTransactionFilterDomain(persistence TransactionFilter) (*filter.TransactionFilter, error) {
	statuses := make([]filter.TransactionStatus, 0, len(persistence.Statuses))
	for _, status := range persistence.Statuses {
		statuses = append(statuses, filter.TransactionStatus(status))
	}
	return filter.NewTransactionFilter(
		persistence.ID,
		filter.Name(persistence.Name),
		persistence.NodeID,
		filter.IdentifierType(persistence.IdentifierType),
		persistence.Value,
		statuses,
	)
}
