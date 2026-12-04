package descriptor

import "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/node"

type Node interface {
	Descriptor[*node.Node]
}
