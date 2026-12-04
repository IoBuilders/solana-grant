package interactor

import (
	"context"
	"errors"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/block"
)

// ErrNoActiveSubscription is returned by TransactionInteractor.UpdateTransactionsAddresses
// when there is no active subscription to update.
var ErrNoActiveSubscription = errors.New("transaction subscription does not exist")

// Type discriminates the kind of interaction performed against a Node.
//
// Reserved for future support: non-block interaction kinds.
type Type string

const (
	TypeBlock       Type = "BLOCK"
	TypeTransaction Type = "TRANSACTION"
)

func (t Type) IsValid() bool {
	switch t {
	case TypeBlock, TypeTransaction:
		return true
	}
	return false
}

func (t Type) String() string {
	return string(t)
}

// Interactor is the base contract for on-demand interactions with a Node.
type Interactor interface {
	Type() Type
}

// BlockInteractor fetches chain data from a Node on demand. Implementations
// return TypeBlock from Type().
type BlockInteractor interface {
	Interactor

	// GetBlock returns the block at slot. If the leader skipped slot, the
	// returned error wraps block.ErrSlotSkipped. If the block exists but
	// is not yet available on the node, it wraps block.ErrBlockNotAvailable.
	// If the block was pruned from the node's storage, it wraps
	// block.ErrBlockCleanedUp.
	GetBlock(ctx context.Context, slot uint64) (*block.SolanaBlock, error)

	// GetSlot returns the node's current slot, at the same implicit
	// commitment level GetBlock resolves against, so callers can compare
	// a requested slot with it directly.
	GetSlot(ctx context.Context) (uint64, error)

	// GetBlocks returns, in ascending order, the slots in [startSlot, endSlot]
	// (both inclusive) that have a block, at the same implicit commitment
	// level GetBlock resolves against. A slot the leader skipped is never
	// returned, so callers can fetch only the slots that resolve to a block.
	// Implementations make a single request and don't split the range:
	// callers keep it within node.MaxPollSlotRange slots, the widest range a
	// Solana node accepts.
	GetBlocks(ctx context.Context, startSlot, endSlot uint64) ([]uint64, error)
}

// TransactionInteractor fetches transactions from a Node using a subscription. Implementations
// return TypeTransaction from Type().
type TransactionInteractor interface {
	Interactor

	// Subscribe streams the transactions touching addresses, starting at slot
	// (from now when slot is nil). The update channel delivers, in stream
	// order, the transactions and the slots reached at the node's commitment:
	// a slot's update comes after its transactions. An error creating the
	// subscription is returned synchronously; one during the subscription is
	// sent on the error channel.
	Subscribe(ctx context.Context, addresses []string, slot *uint64) (<-chan block.SolanaSubscriptionUpdate, <-chan error, error)

	// UpdateTransactionsAddresses updates the transactions addresses that the interactor uses to
	// retrieves the transactions in the channel returned by Subscribe method.
	// Do not make sense to include slot here as a parameter as update is for existing subscriptions.
	// It returns ErrNoActiveSubscription when there is no active subscription.
	UpdateTransactionsAddresses(ctx context.Context, addresses []string) error

	// GetFirstAvailableSlot returns the first slot that is available for the transaction subscription.
	// Nil means there is not slot available.
	GetFirstAvailableSlot(ctx context.Context) (*uint64, error)

	// StopSubscription stops the current subscription. Should be called after receiving an error in the error channel of the subscription
	Stop() error

	// CloseSubscription closes the subscription completely. Should be called when cancelling the main context.
	Close()
}
