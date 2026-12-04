package node

import (
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

// BackfillRpc is the JSON-RPC endpoint a GRPC node reads slots from when they
// fall outside the gRPC replay window. It is read at the node's commitment.
type BackfillRpc struct {
	Connection   common.Connection
	Subscription SubscriptionConfiguration
}

func NewBackfillRpc(connection common.Connection, subscription SubscriptionConfiguration) (BackfillRpc, error) {
	b := BackfillRpc{
		Connection:   connection,
		Subscription: subscription,
	}
	if err := b.validate(); err != nil {
		return BackfillRpc{}, err
	}
	return b, nil
}

// validate only accepts POLL over HTTP: backfill reads blocks through
// JSON-RPC requests.
func (b BackfillRpc) validate() error {
	if b.Connection == nil {
		return domainerrors.NewEmptyFieldError("Connection", "BackfillRpc")
	}
	if err := b.Connection.Validate(); err != nil {
		return err
	}
	if b.Connection.ConnectionType() != common.ConnectionTypeHttp {
		return domainerrors.NewInvalidFieldError("Connection", "BackfillRpc", "only HTTP connections are supported")
	}
	if b.Subscription.MethodConfiguration == nil {
		return domainerrors.NewEmptyFieldError("Subscription", "BackfillRpc")
	}
	if b.Subscription.MethodConfiguration.Method() != SubscriptionMethodPoll {
		return domainerrors.NewInvalidFieldError("Subscription", "BackfillRpc", "only the POLL subscription method is supported")
	}
	return nil
}
