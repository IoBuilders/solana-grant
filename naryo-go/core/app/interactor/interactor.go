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

// BlockInteractor fetches chain data from a Node on demand, whatever its
// chain. A block number is the block's position in the chain: the slot on
// Solana, the block number on EVM chains. Implementations return TypeBlock
// from Type().
type BlockInteractor interface {
	Interactor

	// GetBlock returns the block at number. If the block exists but is not
	// yet available on the node, the returned error wraps
	// block.ErrBlockNotAvailable. If the block was pruned from the node's
	// storage, it wraps block.ErrBlockCleanedUp. On Solana, if the leader
	// skipped the slot, it wraps block.ErrSlotSkipped.
	GetBlock(ctx context.Context, number uint64) (block.Block, error)

	// GetCurrentBlockNumber returns the node's current block number, at the
	// same implicit commitment level GetBlock resolves against, so callers
	// can compare a requested block number with it directly.
	GetCurrentBlockNumber(ctx context.Context) (uint64, error)

	// GetBlocks returns, in ascending order, the block numbers in
	// [startNumber, endNumber] (both inclusive) that have a block, at the same
	// implicit commitment level GetBlock resolves against, so callers can
	// fetch only the numbers that resolve to a block. On a chain where every
	// number has a block, that is the whole range. On Solana, a slot the
	// leader skipped is never returned; implementations make a single request
	// and don't split the range, so callers keep it within
	// node.MaxPollSlotRange slots, the widest range a Solana node accepts.
	GetBlocks(ctx context.Context, startNumber, endNumber uint64) ([]uint64, error)
}

// EvmBlockInteractor is a BlockInteractor with the operations only EVM chains
// have. Its GetBlock returns a *block.EvmBlock.
type EvmBlockInteractor interface {
	BlockInteractor

	// GetLogs returns every log emitted in the block with hash blockHash, in
	// log index order.
	GetLogs(ctx context.Context, blockHash string) ([]block.EvmLog, error)

	// GetTransactionReceipt returns the receipt of the transaction with hash
	// transactionHash. If the node has no receipt for it (yet), the returned
	// error wraps block.ErrBlockNotAvailable.
	GetTransactionReceipt(ctx context.Context, transactionHash string) (*block.EvmReceipt, error)

	// GetRevertReason returns why the failed transaction with hash
	// transactionHash reverted, or nil when no reason can be obtained. It is
	// an approximation: the transaction is run again on the state its block
	// started from, without the block's previous transactions, so the node
	// must still hold that state. Prefer the receipt's RevertReason when set.
	GetRevertReason(ctx context.Context, transactionHash string) (*string, error)

	// SubscribeNewBlocks streams the number of every new block at the head of
	// the chain until ctx is done, whatever commitment GetBlock and
	// GetCurrentBlockNumber resolve against. A reorg delivers the replaced
	// numbers again, and past blocks are never delivered. An error creating
	// the subscription is returned synchronously; one that ends it later is
	// sent on the error channel. The block channel is closed when the
	// subscription ends. It needs a WebSocket connection.
	SubscribeNewBlocks(ctx context.Context) (<-chan uint64, <-chan error, error)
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
