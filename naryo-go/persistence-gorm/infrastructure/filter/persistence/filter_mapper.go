package filterpersistence

import "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"

func FromFilterDomain(domain filter.Filter) Filter {
	return Filter{
		ID:     domain.ID(),
		Name:   string(domain.Name()),
		NodeID: domain.NodeID(),
	}
}
