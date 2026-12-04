package configurationmanager

import (
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/node"
)

type NodeConfigurationManager interface {
	CollectionConfigurationManager[*node.Node]
}
