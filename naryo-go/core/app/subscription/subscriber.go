package subscription

import (
	"context"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/logging"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/node"
)

// Subscriber is the base contract of every Node subscription.
type Subscriber interface {
	Subscribe(ctx context.Context)
}

func logFailAttempt(nodeName node.Name) func(ctx context.Context, attempt int, err error) error {
	return func(ctx context.Context, attempt int, err error) error {
		logging.ErrorWithCtx(ctx, "Subscription failed, retrying...", "node", nodeName, "error", err, "attempt", attempt)
		return nil
	}
}
