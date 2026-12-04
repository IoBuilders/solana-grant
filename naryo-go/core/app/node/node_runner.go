package node

import (
	"context"
	"sync/atomic"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/dispatch"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/observability/metrics"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/relay"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/store"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/subscription"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/node"
	"go.opentelemetry.io/otel/trace"
)

type NodeRunner interface {
	Run(ctx context.Context) error
	Stop(ctx context.Context) error
	IsRunning() bool
	GetNode() *node.Node
	GetSusbcriber() subscription.Subscriber
	GetDispatcher() dispatch.Dispatcher
}

type DefaultNodeRunner struct {
	running         atomic.Bool
	cancelFunc      context.CancelFunc
	node            *node.Node
	subscriber      subscription.Subscriber
	dispatcher      dispatch.Dispatcher
	eventStoreStore store.EventStoreStore
	tracer          trace.Tracer
	metricsRegistry *metrics.Registry
}

func NewDefaultNodeRunner(
	node *node.Node,
	subscriber subscription.Subscriber,
	dispatcher dispatch.Dispatcher,
	eventStoreStore store.EventStoreStore,
	tracer trace.Tracer,
	metricsRegistry *metrics.Registry,
) *DefaultNodeRunner {
	return &DefaultNodeRunner{node: node, subscriber: subscriber, dispatcher: dispatcher, eventStoreStore: eventStoreStore, tracer: tracer, metricsRegistry: metricsRegistry}
}

func (r *DefaultNodeRunner) Run(ctx context.Context) error {
	if r.running.Load() {
		return nil
	}
	nodeCtx, cancelFunc := context.WithCancel(ctx)
	r.cancelFunc = cancelFunc
	r.subscriber.Subscribe(nodeCtx)
	r.startEventStoreAndJanitorWorkers(nodeCtx)
	r.running.Store(true)
	return nil
}

func (r *DefaultNodeRunner) Stop(ctx context.Context) error {
	if r.running.Load() {
		r.cancelFunc()
		r.running.Store(false)
	}
	return nil
}

func (r *DefaultNodeRunner) IsRunning() bool {
	return r.running.Load()
}

func (r *DefaultNodeRunner) GetNode() *node.Node {
	return r.node
}

func (r *DefaultNodeRunner) GetSusbcriber() subscription.Subscriber {
	return r.subscriber
}

func (r *DefaultNodeRunner) GetDispatcher() dispatch.Dispatcher {
	return r.dispatcher
}

func (r *DefaultNodeRunner) startEventStoreAndJanitorWorkers(ctx context.Context) {
	if r.node.Subscription.AsyncProcessing {
		rl := relay.NewMemoryRelay(r.dispatcher, r.eventStoreStore, r.tracer, r.metricsRegistry)
		eventStoreWorker := relay.NewStoreWorker(r.node.EventStore.Interval, r.node.EventStore.BatchSize, r.eventStoreStore, rl)
		eventStoreWorker.Start(ctx)

		janitorWorker := relay.NewJanitorWorker(
			r.eventStoreStore,
			r.node.Janitor.Interval,
			r.node.Janitor.Threshold,
		)
		janitorWorker.Start(ctx)
	}
}

var _ NodeRunner = (*DefaultNodeRunner)(nil)
