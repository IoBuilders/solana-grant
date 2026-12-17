package config

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"

	"github.com/google/uuid"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/node"
)

type NodeProperties struct {
	ID           string                     `mapstructure:"id"`
	Name         string                     `mapstructure:"name"`
	Type         string                     `mapstructure:"type"`
	Commitment   string                     `mapstructure:"commitment"`
	Connection   NodeConnectionProperties   `mapstructure:"connection"`
	Subscription NodeSubscriptionProperties `mapstructure:"subscription"`
	BackfillRpc  *NodeBackfillRpcProperties `mapstructure:"backfillRpc"`
	EventStore   *EventStoreProperties      `mapstructure:"eventStore"`
	Janitor      *JanitorProperties         `mapstructure:"janitor"`
}

// NodeBackfillRpcProperties is the optional RPC endpoint of a GRPC node. It
// takes the node's commitment.
type NodeBackfillRpcProperties struct {
	Connection   NodeConnectionProperties   `mapstructure:"connection"`
	Subscription NodeSubscriptionProperties `mapstructure:"subscription"`
}

type NodeConnectionProperties struct {
	Type      string                       `mapstructure:"type"`
	Endpoint  NodeEndpointProperties       `mapstructure:"endpoint"`
	Retry     RetryConfigurationProperties `mapstructure:"retry"`
	RateLimit *RateLimitProperties         `mapstructure:"rateLimit"`
}

// RateLimitProperties is a connection's RPC quota: the buckets its methods
// are limited by, and how a 429's retry-after header is read.
type RateLimitProperties struct {
	RetryAfterHeader       string                      `mapstructure:"retryAfterHeader"`
	RetryAfterHeaderFormat string                      `mapstructure:"retryAfterHeaderFormat"`
	RetryAfterMultiplier   float64                     `mapstructure:"retryAfterMultiplier"`
	Buckets                []RateLimitBucketProperties `mapstructure:"buckets"`
}

// RateLimitBucketProperties is one bucket of a rate limit. RequestsPerMinute
// 0 means unlimited.
type RateLimitBucketProperties struct {
	Name              string   `mapstructure:"name"`
	RequestsPerMinute int      `mapstructure:"requestsPerMinute"`
	Methods           []string `mapstructure:"methods"`
	MatchAll          bool     `mapstructure:"matchAll"`
}

type NodeEndpointProperties struct {
	URL string `mapstructure:"url"`
}

// RetryConfigurationProperties is a connection's retry policy, used by the
// node's subscriber. It has no maxRetries: a subscriber always retries with
// common.InfiniteRetries attempts.
type RetryConfigurationProperties struct {
	InitialDelay time.Duration `mapstructure:"initialDelay"`
	MaxDelay     time.Duration `mapstructure:"maxDelay"`
	Multiplier   float64       `mapstructure:"multiplier"`
}

type NodeSubscriptionProperties struct {
	Method               string        `mapstructure:"method"`
	InitialCursor        uint64        `mapstructure:"initialCursor"`
	AsyncProcessing      bool          `mapstructure:"asyncProcessing"`
	Interval             time.Duration `mapstructure:"interval"`
	MaxSlotRange         uint64        `mapstructure:"maxSlotRange"`
	Token                string        `mapstructure:"token"`
	BufferSize           int           `mapstructure:"bufferSize"`
	MaxAccountsPerFilter int           `mapstructure:"maxAccountsPerFilter"`
	CheckpointInterval   time.Duration `mapstructure:"checkpointInterval"`
}

type EventStoreProperties struct {
	Interval  time.Duration `mapstructure:"interval"`
	BatchSize int           `mapstructure:"batchSize"`
}

type JanitorProperties struct {
	Threshold time.Duration `mapstructure:"threshold"`
	Interval  time.Duration `mapstructure:"interval"`
}

func (n *NodeProperties) Map() (*node.Node, error) {
	id, err := uuid.Parse(n.ID)
	if err != nil {
		return nil, err
	}
	subscriptionMethod, err := mapSubscriptionMethod(n.Subscription)
	if err != nil {
		return nil, err
	}
	connection, err := mapConnection(n.Connection)
	if err != nil {
		return nil, err
	}
	subscription, err := node.NewSubscriptionConfiguration(subscriptionMethod, n.Subscription.InitialCursor, n.Subscription.AsyncProcessing)
	if err != nil {
		return nil, err
	}
	eventStore, err := mapEventStore(n.EventStore)
	if err != nil {
		return nil, err
	}
	janitor, err := mapJanitor(n.Janitor)
	if err != nil {
		return nil, err
	}
	commitment := common.Commitment(strings.ToUpper(strings.TrimSpace(n.Commitment)))
	switch n.Type {
	case node.TypeSolana.String():
		backfillRpc, err := mapBackfillRpc(n.BackfillRpc, n.Subscription.AsyncProcessing)
		if err != nil {
			return nil, err
		}
		return node.NewSolanaNode(id, node.Name(n.Name), connection, subscription, commitment, backfillRpc, eventStore, janitor)
	case node.TypeEvm.String():
		// NewEvmNode takes no backfillRpc: reject it rather than ignore it.
		if n.BackfillRpc != nil {
			return nil, errors.New("backfillRpc: not supported for EVM nodes")
		}
		return node.NewEvmNode(id, node.Name(n.Name), connection, subscription, commitment, eventStore, janitor)
	default:
		return nil, fmt.Errorf("unsupported node type: %s", n.Type)
	}
}

func mapSubscriptionMethod(p NodeSubscriptionProperties) (node.SubscriptionMethodConfiguration, error) {
	switch p.Method {
	case node.SubscriptionMethodPoll.String():
		return node.NewPollBlockSubscriptionMethodConfiguration(p.Interval, p.MaxSlotRange)
	case node.SubscriptionMethodPubSub.String():
		return node.NewPubSubBlockSubscriptionMethodConfiguration(), nil
	case node.SubscriptionMethodGrpc.String():
		return node.NewGrpcTransactionSubscriptionMethodConfiguration(p.Token, p.BufferSize, p.MaxAccountsPerFilter, p.CheckpointInterval)
	default:
		return nil, fmt.Errorf("invalid subscription method: %s", p.Method)
	}
}

func mapConnection(p NodeConnectionProperties) (common.Connection, error) {
	// The subscriber ignores MaxRetries and always retries with
	// common.InfiniteRetries, so the connection carries that value too.
	retry, err := common.NewRetryConfiguration(common.InfiniteRetries, p.Retry.InitialDelay, p.Retry.MaxDelay, p.Retry.Multiplier)
	if err != nil {
		return nil, err
	}
	if err := validateRetrierLimits(retry); err != nil {
		return nil, err
	}
	connectionEndpoint, err := common.NewConnectionEndpointFromURL(p.Endpoint.URL)
	if err != nil {
		return nil, err
	}
	rateLimit, err := mapRateLimit(p.RateLimit)
	if err != nil {
		return nil, fmt.Errorf("rateLimit: %w", err)
	}
	// Each case checks its own error so a failed constructor's nil pointer is
	// never returned as a non-nil common.Connection.
	switch p.Type {
	case common.ConnectionTypeHttp.String():
		connection, err := common.NewHttpConnection(connectionEndpoint, retry, rateLimit)
		if err != nil {
			return nil, err
		}
		return connection, nil
	case common.ConnectionTypeWs.String():
		if rateLimit != nil {
			return nil, fmt.Errorf("rateLimit: %w", domainerrors.NewInvalidFieldError(
				"RateLimit", "WsConnection", "only supported on HTTP connections"))
		}
		connection, err := common.NewWsConnection(connectionEndpoint, retry)
		if err != nil {
			return nil, err
		}
		return connection, nil
	default:
		return nil, fmt.Errorf("invalid connection type: %s", p.Type)
	}
}

// mapRateLimit returns nil when the connection has no rateLimit configured.
func mapRateLimit(p *RateLimitProperties) (*common.RateLimitConfiguration, error) {
	if p == nil {
		return nil, nil
	}
	buckets := make([]common.RateLimitBucket, 0, len(p.Buckets))
	for i, b := range p.Buckets {
		bucket, err := common.NewRateLimitBucket(b.Name, b.RequestsPerMinute, b.Methods, b.MatchAll)
		if err != nil {
			return nil, fmt.Errorf("buckets[%d]: %w", i, err)
		}
		buckets = append(buckets, bucket)
	}
	return common.NewRateLimitConfiguration(
		p.RetryAfterHeader,
		common.RetryAfterHeaderFormat(strings.TrimSpace(p.RetryAfterHeaderFormat)),
		p.RetryAfterMultiplier,
		buckets,
	)
}

// mapBackfillRpc returns nil when the node has no backfillRpc configured. Its
// errors are prefixed with "backfillRpc:" so they can't be mistaken for errors
// in the node's own connection or subscription.
func mapBackfillRpc(p *NodeBackfillRpcProperties, asyncProcessing bool) (*node.BackfillRpc, error) {
	if p == nil {
		return nil, nil
	}
	method, err := mapSubscriptionMethod(p.Subscription)
	if err != nil {
		return nil, fmt.Errorf("backfillRpc: %w", err)
	}
	connection, err := mapConnection(p.Connection)
	if err != nil {
		return nil, fmt.Errorf("backfillRpc: %w", err)
	}
	subscription, err := node.NewSubscriptionConfiguration(method, p.Subscription.InitialCursor, asyncProcessing)
	if err != nil {
		return nil, fmt.Errorf("backfillRpc: %w", err)
	}
	backfillRpc, err := node.NewBackfillRpc(connection, subscription)
	if err != nil {
		return nil, fmt.Errorf("backfillRpc: %w", err)
	}
	return &backfillRpc, nil
}

func mapEventStore(p *EventStoreProperties) (*node.EventStore, error) {
	if p == nil {
		return nil, nil
	}
	es, err := node.NewEventStore(p.Interval, p.BatchSize)
	if err != nil {
		return nil, fmt.Errorf("eventStore: %w", err)
	}
	return es, nil
}

func mapJanitor(p *JanitorProperties) (*node.Janitor, error) {
	if p == nil {
		return nil, nil
	}
	j, err := node.NewJanitor(p.Threshold, p.Interval)
	if err != nil {
		return nil, fmt.Errorf("janitor: %w", err)
	}
	return j, nil
}
