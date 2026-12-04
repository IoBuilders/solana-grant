package descriptor

import "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"

type Filter interface {
	Descriptor[filter.Filter]
}
