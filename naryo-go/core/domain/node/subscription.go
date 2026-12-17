package node

import (
	"fmt"
	"time"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

// SubscriptionMethod discriminates the subscription from a Node.
type SubscriptionMethod string

const (
	SubscriptionMethodPubSub SubscriptionMethod = "PUBSUB"
	SubscriptionMethodPoll   SubscriptionMethod = "POLL"
	SubscriptionMethodGrpc   SubscriptionMethod = "GRPC"
)

func (m SubscriptionMethod) IsValid() bool {
	switch m {
	case SubscriptionMethodPubSub, SubscriptionMethodPoll, SubscriptionMethodGrpc:
		return true
	}
	return false
}

func (m SubscriptionMethod) String() string {
	return string(m)
}

// SubscriptionMethodConfiguration carries the settings specific to one
// SubscriptionMethod.
type SubscriptionMethodConfiguration interface {
	Method() SubscriptionMethod
}

// MaxPollSlotRange is the widest slot range a Solana node accepts in a
// single getBlocks call. It is the default and the upper bound of
// PollBlockSubscriptionMethodConfiguration.MaxSlotRange.
const MaxPollSlotRange uint64 = 500_000

// PollBlockSubscriptionMethodConfiguration subscribes by polling the node at
// a fixed interval. Each poll lists the slots that have a block in at most
// MaxSlotRange slots, so catching up on a long gap takes several polls.
type PollBlockSubscriptionMethodConfiguration struct {
	Interval     time.Duration
	MaxSlotRange uint64
}

// NewPollBlockSubscriptionMethodConfiguration builds a poll configuration.
// A zero maxSlotRange defaults to MaxPollSlotRange.
func NewPollBlockSubscriptionMethodConfiguration(interval time.Duration, maxSlotRange uint64) (PollBlockSubscriptionMethodConfiguration, error) {
	if interval <= 0 {
		return PollBlockSubscriptionMethodConfiguration{}, domainerrors.NewInvalidFieldError(
			"Interval", "PollBlockSubscriptionMethodConfiguration", "must be > 0",
		)
	}
	if maxSlotRange == 0 {
		maxSlotRange = MaxPollSlotRange
	}
	if maxSlotRange > MaxPollSlotRange {
		return PollBlockSubscriptionMethodConfiguration{}, domainerrors.NewInvalidFieldError(
			"MaxSlotRange", "PollBlockSubscriptionMethodConfiguration", fmt.Sprintf("must be <= %d", MaxPollSlotRange),
		)
	}
	return PollBlockSubscriptionMethodConfiguration{Interval: interval, MaxSlotRange: maxSlotRange}, nil
}

func (PollBlockSubscriptionMethodConfiguration) Method() SubscriptionMethod {
	return SubscriptionMethodPoll
}

// PubSubBlockSubscriptionMethodConfiguration subscribes through the node's
// native publish/subscribe notifications.
type PubSubBlockSubscriptionMethodConfiguration struct{}

func NewPubSubBlockSubscriptionMethodConfiguration() PubSubBlockSubscriptionMethodConfiguration {
	return PubSubBlockSubscriptionMethodConfiguration{}
}

func (PubSubBlockSubscriptionMethodConfiguration) Method() SubscriptionMethod {
	return SubscriptionMethodPubSub
}

const DefaultGrpcCheckpointInterval = 30 * time.Second

// GrpcTransactionSubscriptionMethodConfiguration configures a GRPC node's
// transaction stream. MaxAccountsPerFilter is the most addresses per
// transaction filter; 0 sends them all in one filter. CheckpointInterval is
// how often the stream saves its latest slot; the constructor turns 0 into
// DefaultGrpcCheckpointInterval.
type GrpcTransactionSubscriptionMethodConfiguration struct {
	Token                string
	BufferSize           int
	MaxAccountsPerFilter int
	CheckpointInterval   time.Duration
}

func NewGrpcTransactionSubscriptionMethodConfiguration(token string, bufferSize int, maxAccountsPerFilter int, checkpointInterval time.Duration) (GrpcTransactionSubscriptionMethodConfiguration, error) {
	if token == "" {
		return GrpcTransactionSubscriptionMethodConfiguration{}, domainerrors.NewEmptyFieldError("GrpcTransactionSubscriptionMethodConfiguration", "Token")
	}
	if bufferSize <= 0 {
		return GrpcTransactionSubscriptionMethodConfiguration{}, domainerrors.NewInvalidFieldError(
			"BufferSize", "GrpcTransactionSubscriptionMethodConfiguration", "must be > 0",
		)
	}
	if maxAccountsPerFilter < 0 {
		return GrpcTransactionSubscriptionMethodConfiguration{}, domainerrors.NewInvalidFieldError(
			"MaxAccountsPerFilter", "GrpcTransactionSubscriptionMethodConfiguration", "must be >= 0 (0 = no limit)",
		)
	}
	if checkpointInterval < 0 {
		return GrpcTransactionSubscriptionMethodConfiguration{}, domainerrors.NewInvalidFieldError(
			"CheckpointInterval", "GrpcTransactionSubscriptionMethodConfiguration", "must be >= 0 (0 = default)",
		)
	}
	if checkpointInterval == 0 {
		checkpointInterval = DefaultGrpcCheckpointInterval
	}
	return GrpcTransactionSubscriptionMethodConfiguration{
		Token:                token,
		BufferSize:           bufferSize,
		MaxAccountsPerFilter: maxAccountsPerFilter,
		CheckpointInterval:   checkpointInterval,
	}, nil
}

func (GrpcTransactionSubscriptionMethodConfiguration) Method() SubscriptionMethod {
	return SubscriptionMethodGrpc
}

// SubscriptionConfiguration describes how a Node ingests data,
// starting from InitialCursor.
type SubscriptionConfiguration struct {
	MethodConfiguration SubscriptionMethodConfiguration
	InitialCursor       uint64 // Slot in Solana and block in EVM
	FinalSlot           *uint64
	AsyncProcessing     bool
}

func NewSubscriptionConfiguration(methodConfiguration SubscriptionMethodConfiguration, initialCursor uint64, asyncProcessing bool) (SubscriptionConfiguration, error) {
	if methodConfiguration == nil {
		return SubscriptionConfiguration{}, domainerrors.NewEmptyFieldError(
			"MethodConfiguration", "SubscriptionConfiguration",
		)
	}
	return SubscriptionConfiguration{
		MethodConfiguration: methodConfiguration,
		InitialCursor:       initialCursor,
		AsyncProcessing:     asyncProcessing,
	}, nil
}
