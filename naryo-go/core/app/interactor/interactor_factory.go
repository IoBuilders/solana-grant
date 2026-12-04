package interactor

import "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/node"

type Factory[I Interactor] interface {
	New(n *node.Node) (I, error)
}
