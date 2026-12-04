package configurationmanager

import (
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
)

type FilterConfigurationManager interface {
	CollectionConfigurationManager[filter.Filter]
}
