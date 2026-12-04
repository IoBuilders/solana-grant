package interactor

import (
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/interactor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/node"
)

type HeliusSdkInteractorFactory struct{}

func NewHeliusSdkInteractorFactory() *HeliusSdkInteractorFactory {
	return &HeliusSdkInteractorFactory{}
}

func (*HeliusSdkInteractorFactory) New(n *node.Node) (interactor.TransactionInteractor, error) {
	// Not returned directly: on error, NewHeliusSdk's nil *HeliusSdk would
	// become a non-nil TransactionInteractor.
	h, err := NewHeliusSdk(n)
	if err != nil {
		return nil, err
	}
	return h, nil
}

var _ interactor.Factory[interactor.TransactionInteractor] = (*HeliusSdkInteractorFactory)(nil)
