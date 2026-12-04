package interactor

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/helius-labs/laserstream-sdk/go"
	"github.com/helius-labs/laserstream-sdk/go/proto"
	"github.com/mr-tron/base58"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/interactor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/logging"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/block"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/node"
)

type HeliusSdk struct {
	client               *laserstream.Client
	active               bool // Assume we are going to have 1 subscription per interactor
	cancel               context.CancelFunc
	mu                   sync.Mutex
	nodeName             string
	updates              chan block.SolanaSubscriptionUpdate
	errChan              chan error
	commitment           *laserstream.CommitmentLevel
	slotStatus           proto.SlotStatus
	maxAccountsPerFilter int
	requestedAddresses   atomic.Int64
	requestedFilters     atomic.Int64
}

func NewHeliusSdk(n *node.Node) (*HeliusSdk, error) {
	if n.Subscription.MethodConfiguration.Method() != node.SubscriptionMethodGrpc {
		return nil, fmt.Errorf("invalid node subscription: %s", n.Subscription.MethodConfiguration.Method())
	}
	subscriptionCfg := n.Subscription.MethodConfiguration.(node.GrpcTransactionSubscriptionMethodConfiguration)
	c, err := mapCommitment(n.Commitment)
	if err != nil {
		return nil, err
	}
	slotStatus, err := mapSlotStatus(n.Commitment)
	if err != nil {
		return nil, err
	}
	client := laserstream.NewClient(laserstream.LaserstreamConfig{
		Endpoint: n.Connection.ConnectionEndpoint().URL(),
		APIKey:   subscriptionCfg.Token,
		// Replay only lets us pass FromSlot: with Replay false, the SDK drops it even if set
		Replay: new(true),
		// No reconnection at SDK level: stream errors reach onError right away and the subscriber retries
		MaxReconnectAttempts: new(1),
	})
	return &HeliusSdk{
		client:               client,
		updates:              make(chan block.SolanaSubscriptionUpdate, subscriptionCfg.BufferSize),
		errChan:              make(chan error, 1),
		commitment:           c,
		slotStatus:           slotStatus,
		nodeName:             n.Name.String(),
		maxAccountsPerFilter: subscriptionCfg.MaxAccountsPerFilter,
	}, nil
}

// Subscribe subscribes to the transactions touching addresses, starting at
// slot (or from now when slot is nil), and returns the channels the mapped
// updates (transactions and slots reached at the node's commitment, in stream
// order) and subscription errors are delivered on. Only one subscription may
// be active at a time; call Stop before subscribing again.
//
// Resubscribing after Stop must not happen immediately: wait some time first
// (the retry mechanism's delay covers this). The laserstream SDK's Unsubscribe
// cancels its background stream goroutine but does not wait for it to exit,
// and that goroutine still closes the connection and resets the client's state
// on its way out. Because the same laserstream.Client is reused, a new
// subscription started before it finishes could have its connection closed or
// its state reset by the old one. The goroutine exits within milliseconds of
// cancellation, so a delay of a few hundred milliseconds or more is enough.
func (h *HeliusSdk) Subscribe(ctx context.Context, addresses []string, slot *uint64) (<-chan block.SolanaSubscriptionUpdate, <-chan error, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.active {
		return nil, nil, fmt.Errorf("transaction subscription already exists")
	}
	req, err := h.newSubscribeRequest(addresses, slot)
	if err != nil {
		return nil, nil, err
	}

	subsCtx, cancel := context.WithCancel(ctx)
	if err := h.client.SubscribeWithContext(subsCtx, req, h.onUpdate(subsCtx), h.onError(subsCtx)); err != nil {
		cancel()
		return nil, nil, fmt.Errorf("error when subscribing using GRPC: %w", err)
	}
	h.active = true
	h.cancel = cancel

	return h.updates, h.errChan, nil
}

// UpdateTransactionsAddresses replaces the addresses of the active subscription
// without reconnecting. The new filter applies from now on: there is no replay
// for newly added addresses. It returns interactor.ErrNoActiveSubscription when
// there is no active subscription.
func (h *HeliusSdk) UpdateTransactionsAddresses(_ context.Context, addresses []string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.active {
		return interactor.ErrNoActiveSubscription
	}
	req, err := h.newSubscribeRequest(addresses, nil)
	if err != nil {
		return err
	}
	if err := h.client.Write(req); err != nil {
		return fmt.Errorf("error when updating subscription using GRPC: %w", err)
	}

	return nil
}

func (h *HeliusSdk) GetFirstAvailableSlot(ctx context.Context) (*uint64, error) {
	info, err := h.client.SubscribeReplayInfo(ctx)
	if err != nil {
		return nil, fmt.Errorf("error when getting first available slot using GRPC: %w", err)
	}
	return info.FirstAvailable, nil
}

func (h *HeliusSdk) Stop() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.active {
		return fmt.Errorf("transaction subscription does not exist")
	}
	h.cancel()
	h.client.Unsubscribe()
	h.active = false
	h.cancel = nil
	// No need to clean channels, because transactions in buffer should be processed, and as sdk stops subscription after sending the error, no more error will be sent
	return nil
}

func (h *HeliusSdk) Close() {
	_ = h.Stop()
	h.client.Close()
}

func (h *HeliusSdk) Type() interactor.Type {
	return interactor.TypeTransaction
}

// newSubscribeRequest builds the request for addresses, spread over several
// transaction filters of at most maxAccountsPerFilter addresses when it's set,
// plus a slots filter at the subscription commitment. Every request carries
// the slots filter: a Write replaces the slots filters of the subscription.
func (h *HeliusSdk) newSubscribeRequest(addresses []string, slot *uint64) (*laserstream.SubscribeRequest, error) {
	if len(addresses) == 0 {
		return nil, fmt.Errorf("no addresses provided when creating subscription request")
	}
	filters := map[string]*laserstream.SubscribeRequestFilterTransactions{}
	name := fmt.Sprintf("%s-subscription", h.nodeName)
	if h.maxAccountsPerFilter == 0 || len(addresses) <= h.maxAccountsPerFilter {
		filters[name] = transactionsFilter(addresses)
	} else {
		for i, start := 0, 0; start < len(addresses); i, start = i+1, start+h.maxAccountsPerFilter {
			end := min(start+h.maxAccountsPerFilter, len(addresses))
			filters[fmt.Sprintf("%s-%d", name, i)] = transactionsFilter(addresses[start:end])
		}
	}
	h.requestedAddresses.Store(int64(len(addresses)))
	h.requestedFilters.Store(int64(len(filters)))
	return &laserstream.SubscribeRequest{
		FromSlot:     slot,
		Commitment:   h.commitment,
		Transactions: filters,
		Slots: map[string]*laserstream.SubscribeRequestFilterSlots{
			fmt.Sprintf("%s-slots", h.nodeName): {FilterByCommitment: new(true), InterslotUpdates: new(false)},
		},
	}, nil
}

func transactionsFilter(addresses []string) *laserstream.SubscribeRequestFilterTransactions {
	return &laserstream.SubscribeRequestFilterTransactions{
		AccountInclude: addresses,
		Vote:           new(false),
		Failed:         nil, // Nil to receive successful and failed transactions
	}
}

func mapCommitment(commitment common.Commitment) (*laserstream.CommitmentLevel, error) {
	switch commitment {
	case common.CommitmentUnconfirmed:
		return laserstream.CommitmentLevel_PROCESSED.Enum(), nil
	case common.CommitmentConfirmed:
		return laserstream.CommitmentLevel_CONFIRMED.Enum(), nil
	case common.CommitmentFinalized:
		return laserstream.CommitmentLevel_FINALIZED.Enum(), nil
	default:
		return nil, fmt.Errorf("unsupported commitment: %s", commitment)
	}
}

// mapSlotStatus returns the slot status the slot updates of a subscription at
// commitment report.
func mapSlotStatus(commitment common.Commitment) (proto.SlotStatus, error) {
	switch commitment {
	case common.CommitmentUnconfirmed:
		return proto.SlotStatus_SLOT_PROCESSED, nil
	case common.CommitmentConfirmed:
		return proto.SlotStatus_SLOT_CONFIRMED, nil
	case common.CommitmentFinalized:
		return proto.SlotStatus_SLOT_FINALIZED, nil
	default:
		return 0, fmt.Errorf("unsupported commitment: %s", commitment)
	}
}

func (h *HeliusSdk) onUpdate(ctx context.Context) laserstream.DataCallback {
	return func(update *laserstream.SubscribeUpdate) {
		switch u := update.GetUpdateOneof().(type) {
		case *laserstream.SubscribeUpdate_Transaction:
			if u.Transaction.GetTransaction() == nil {
				return
			}

			tx, err := ToSolanaTransaction(u.Transaction.GetTransaction())
			if err != nil {
				logging.ErrorWithCtx(ctx, "error mapping GRPC transaction",
					"error", err,
					"slot", u.Transaction.GetSlot(),
					"signature", base58.Encode(u.Transaction.GetTransaction().GetSignature()))
				return
			}

			h.send(ctx, block.SolanaSubscriptionTransaction{Slot: u.Transaction.GetSlot(), Transaction: tx})
		case *laserstream.SubscribeUpdate_Slot:
			// Only the slot reached at the subscription commitment
			if u.Slot.GetStatus() != h.slotStatus {
				return
			}
			h.send(ctx, block.SolanaSubscriptionSlot{Slot: u.Slot.GetSlot()})
		default:
			logging.InfoWithCtx(ctx, "GRPC server update not expected", "type", fmt.Sprintf("%T", u))
		}
	}
}

func (h *HeliusSdk) send(ctx context.Context, update block.SolanaSubscriptionUpdate) {
	select {
	case h.updates <- update:
	case <-ctx.Done():
	}
}

func (h *HeliusSdk) onError(ctx context.Context) laserstream.ErrorCallback {
	return func(err error) {
		if err != nil {
			if isInvalidArgument(err) {
				logging.ErrorWithCtx(ctx, "GRPC subscription rejected; if the provider limits pubkeys per filter, set subscription.maxAccountsPerFilter",
					"node", h.nodeName,
					"addresses", h.requestedAddresses.Load(),
					"filters", h.requestedFilters.Load(),
					"maxAccountsPerFilter", h.maxAccountsPerFilter,
					"error", err)
			}
			if !errors.Is(ctx.Err(), context.Canceled) { // Avoid sending the error through the error channel when the subscription has been stopped
				logging.ErrorWithCtx(ctx, "GRPC server error received", "error", err)
				// Non blocking
				select {
				case h.errChan <- err:
				default:
				}
			}
		}
	}
}

// isInvalidArgument matches the gRPC code in the error text: the laserstream
// SDK flattens stream errors to strings, so status.FromError can't read it.
func isInvalidArgument(err error) bool {
	return err != nil && strings.Contains(err.Error(), "code = InvalidArgument")
}

var _ interactor.TransactionInteractor = (*HeliusSdk)(nil)
