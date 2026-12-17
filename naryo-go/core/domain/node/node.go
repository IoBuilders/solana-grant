package node

import (
	"strings"

	"github.com/google/uuid"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

// Node is the aggregate root describing a blockchain node naryo ingests
// events from: its identity, the connection to reach it, the strategy used
// to subscribe to new blocks and the commitment level the chain is read at.
// A CONFIRMED or FINALIZED GRPC node also has a BackfillRpc; it is nil on
// every other node.
type Node struct {
	ID           uuid.UUID
	Name         Name
	Type         Type
	Connection   common.Connection
	Subscription SubscriptionConfiguration
	Commitment   common.Commitment
	BackfillRpc  *BackfillRpc
	EventStore   *EventStore
	Janitor      *Janitor
}

// NewSolanaNode builds a Solana Node. An empty commitment defaults to
// common.CommitmentConfirmed, and a nil backfillRpc means none is configured,
// which is only valid on a non-GRPC or UNCONFIRMED node.
// The remaining node type (HEDERA) will get its own constructor when
// supported.
func NewSolanaNode(id uuid.UUID, name Name, connection common.Connection, subscription SubscriptionConfiguration, commitment common.Commitment, backfillRpc *BackfillRpc, eventStore *EventStore, janitor *Janitor) (*Node, error) {
	return newNode(TypeSolana, id, name, connection, subscription, commitment, backfillRpc, eventStore, janitor)
}

// NewEvmNode builds an EVM Node. An empty commitment defaults to
// common.CommitmentConfirmed. An EVM node never has a BackfillRpc: it can't
// use GRPC, the only subscription method one is accepted on.
func NewEvmNode(id uuid.UUID, name Name, connection common.Connection, subscription SubscriptionConfiguration, commitment common.Commitment, eventStore *EventStore, janitor *Janitor) (*Node, error) {
	return newNode(TypeEvm, id, name, connection, subscription, commitment, nil, eventStore, janitor)
}

func newNode(nodeType Type, id uuid.UUID, name Name, connection common.Connection, subscription SubscriptionConfiguration, commitment common.Commitment, backfillRpc *BackfillRpc, eventStore *EventStore, janitor *Janitor) (*Node, error) {
	if commitment == "" {
		commitment = common.CommitmentConfirmed
	}
	n := &Node{
		ID:           id,
		Name:         name,
		Type:         nodeType,
		Connection:   connection,
		Subscription: subscription,
		Commitment:   commitment,
		BackfillRpc:  backfillRpc,
		EventStore:   eventStore,
		Janitor:      janitor,
	}
	if err := n.validate(); err != nil {
		return nil, err
	}
	return n, nil
}

func (n *Node) validate() error {
	if n.ID == uuid.Nil {
		return domainerrors.NewEmptyFieldError("ID", "Node")
	}
	if strings.TrimSpace(string(n.Name)) == "" {
		return domainerrors.NewEmptyFieldError("Name", "Node")
	}
	if !n.Type.IsValid() {
		return domainerrors.NewInvalidFieldError("Type", "Node", "unsupported node type "+n.Type.String())
	}
	if !n.Commitment.IsValid() {
		return domainerrors.NewInvalidFieldError("Commitment", "Node", "unsupported commitment "+n.Commitment.String())
	}
	if n.Connection == nil {
		return domainerrors.NewEmptyFieldError("Connection", "Node")
	}
	if err := n.Connection.Validate(); err != nil {
		return err
	}
	if n.Subscription.MethodConfiguration == nil {
		return domainerrors.NewEmptyFieldError("Subscription", "Node")
	}
	if err := n.validateSubscriptionMethod(); err != nil {
		return err
	}
	if err := n.validatePollCommitment(); err != nil {
		return err
	}
	if err := n.validateBackfillRpc(); err != nil {
		return err
	}
	if err := n.validateEventStore(); err != nil {
		return err
	}
	return n.validateJanitor()
}

// validatePollCommitment rejects an UNCONFIRMED POLL node: it reads the chain
// with Solana's getBlock and getBlocks at the node's commitment, and neither
// supports a commitment below confirmed.
func (n *Node) validatePollCommitment() error {
	if n.Type == TypeSolana && n.Subscription.MethodConfiguration.Method() == SubscriptionMethodPoll && n.Commitment == common.CommitmentUnconfirmed {
		return domainerrors.NewInvalidFieldError("Commitment", "Node", "not supported with POLL subscriptions, as getBlock/getBlocks need at least CONFIRMED")
	}
	return nil
}

// validateBackfillRpc only allows a BackfillRpc on GRPC nodes: it recovers the
// slots a gRPC stream can no longer replay, so a CONFIRMED or FINALIZED GRPC
// node requires one. It reads blocks at the node's commitment, and Solana's
// getBlock doesn't support a commitment below confirmed, so an UNCONFIRMED
// node can't have one.
func (n *Node) validateBackfillRpc() error {
	if n.Subscription.MethodConfiguration.Method() != SubscriptionMethodGrpc {
		if n.BackfillRpc != nil {
			return domainerrors.NewInvalidFieldError("BackfillRpc", "Node", "only supported for GRPC subscriptions")
		}
		return nil
	}
	if n.BackfillRpc != nil && n.Commitment == common.CommitmentUnconfirmed {
		return domainerrors.NewInvalidFieldError("BackfillRpc", "Node", "not supported with UNCONFIRMED commitment, as getBlock needs at least CONFIRMED")
	}
	if n.BackfillRpc == nil && n.Commitment != common.CommitmentUnconfirmed {
		return domainerrors.NewEmptyFieldError("BackfillRpc", "Node")
	}
	return nil
}

// validateSubscriptionMethod enforces the transport/method pairing: PUBSUB
// needs a streaming transport, so it cannot run over an HTTP connection.
// POLL works over both transports. GRPC needs an HTTP connection without a
// rate limit.
func (n *Node) validateSubscriptionMethod() error {
	method := n.Subscription.MethodConfiguration.Method()
	// GRPC streams Solana transactions (Yellowstone/LaserStream): it has no
	// EVM counterpart.
	if n.Type == TypeEvm && method == SubscriptionMethodGrpc {
		return domainerrors.NewInvalidFieldError(
			"Subscription", "Node",
			"GRPC subscription method is not supported for EVM nodes",
		)
	}
	if n.Connection.ConnectionType() == common.ConnectionTypeHttp && method == SubscriptionMethodPubSub {
		return domainerrors.NewInvalidFieldError(
			"Subscription", "Node",
			"PUBSUB subscription method is not supported over an HTTP connection",
		)
	}
	if n.Connection.ConnectionType() == common.ConnectionTypeWs && method == SubscriptionMethodGrpc {
		return domainerrors.NewInvalidFieldError(
			"Subscription", "Node",
			"GRPC subscription method is not supported over a WebSocket connection",
		)
	}
	// A GRPC node streams over its connection, it doesn't send RPC requests
	// through it: only its BackfillRpc connection can be rate limited.
	if method == SubscriptionMethodGrpc && n.Connection.RateLimitConfiguration() != nil {
		return domainerrors.NewInvalidFieldError(
			"Connection", "Node",
			"rateLimit is not supported on a GRPC node's connection; configure it on backfillRpc.connection",
		)
	}
	return nil
}

func (n *Node) validateEventStore() error {
	if n.Subscription.AsyncProcessing && n.EventStore == nil {
		return domainerrors.NewInvalidFieldError("EventStore", "Node", "is mandatory when subscription processing is asynchronous")
	}
	return nil
}

func (n *Node) validateJanitor() error {
	if n.Subscription.AsyncProcessing && n.Janitor == nil {
		return domainerrors.NewInvalidFieldError("Janitor", "Node", "is mandatory when subscription processing is asynchronous")
	}
	return nil
}
