package node

import (
	"context"
	"fmt"
	"reflect"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/broadcast"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/cache"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/configurationmanager"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/db"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/dispatch"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/interactor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/logging"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/observability/metrics"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/ratelimit"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/retry"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/routing"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/store"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/subscription"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/trigger"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/trigger/contracteventprocessor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/trigger/slotprocessor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/trigger/transactionprocessor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/decoder"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/httpclient"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/node"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/infrastructure/solana"
	"go.opentelemetry.io/otel/trace"
)

type NodeInitializer interface {
	Initialize(ctx context.Context) ([]NodeRunner, error)
}

type DefaultNodeInitializer struct {
	nodeConfigManager                 configurationmanager.NodeConfigurationManager
	broadcasterConfigManager          configurationmanager.BroadcasterConfigurationManager
	broadcasterConfigConfigManager    configurationmanager.BroadcasterConfigurationConfigurationManager
	filterConfigManager               configurationmanager.FilterConfigurationManager
	httpClientConfigManager           configurationmanager.HttpClientConfigurationManager
	triggerRetryConfigManager         configurationmanager.TriggerRetryConfigurationManager
	storeConfigManager                configurationmanager.StoreConfigurationManager
	programErrorRegistryConfigManager configurationmanager.ProgramErrorRegistryConfigurationManager
	producers                         []broadcast.Producer
	d                                 decoder.Decoder
	retryer                           retry.Retryer
	cache                             cache.Cache
	transactionManager                db.TransactionManager
	transactionInteractorFactory      interactor.Factory[interactor.TransactionInteractor]
	latestBlockStore                  store.LatestBlockStore
	eventStoreStore                   store.EventStoreStore
	eventCodec                        dispatch.EventCodec
	eventStores                       map[reflect.Type]any
	filterStores                      map[reflect.Type]any
	tracer                            trace.Tracer
	metricsRegistry                   *metrics.Registry
}

func NewDefaultNodeInitializer(
	nodeConfigManager configurationmanager.NodeConfigurationManager,
	broadcasterConfigManager configurationmanager.BroadcasterConfigurationManager,
	broadcasterConfigConfigManager configurationmanager.BroadcasterConfigurationConfigurationManager,
	filterConfigManager configurationmanager.FilterConfigurationManager,
	httpClientConfigManager configurationmanager.HttpClientConfigurationManager,
	triggerRetryConfigManager configurationmanager.TriggerRetryConfigurationManager,
	storeConfigManager configurationmanager.StoreConfigurationManager,
	programErrorRegistryConfigManager configurationmanager.ProgramErrorRegistryConfigurationManager,
	producers []broadcast.Producer,
	d decoder.Decoder,
	transactionInteractorFactory interactor.Factory[interactor.TransactionInteractor],
	retryer retry.Retryer,
	cache cache.Cache,
	transactionManager db.TransactionManager,
	latestBlockStore store.LatestBlockStore,
	eventStoreStore store.EventStoreStore,
	eventCodec dispatch.EventCodec,
	eventStores map[reflect.Type]any,
	filterStores map[reflect.Type]any,
	tracer trace.Tracer,
	metricsRegistry *metrics.Registry,
) *DefaultNodeInitializer {
	return &DefaultNodeInitializer{
		nodeConfigManager:                 nodeConfigManager,
		broadcasterConfigManager:          broadcasterConfigManager,
		broadcasterConfigConfigManager:    broadcasterConfigConfigManager,
		filterConfigManager:               filterConfigManager,
		httpClientConfigManager:           httpClientConfigManager,
		triggerRetryConfigManager:         triggerRetryConfigManager,
		storeConfigManager:                storeConfigManager,
		programErrorRegistryConfigManager: programErrorRegistryConfigManager,
		producers:                         producers,
		d:                                 d,
		transactionInteractorFactory:      transactionInteractorFactory,
		retryer:                           retryer,
		cache:                             cache,
		transactionManager:                transactionManager,
		latestBlockStore:                  latestBlockStore,
		eventStoreStore:                   eventStoreStore,
		eventCodec:                        eventCodec,
		eventStores:                       eventStores,
		filterStores:                      filterStores,
		tracer:                            tracer,
		metricsRegistry:                   metricsRegistry,
	}
}

func (i *DefaultNodeInitializer) Initialize(ctx context.Context) ([]NodeRunner, error) {
	nodes, err := i.nodeConfigManager.Load(ctx)
	if err != nil {
		return nil, fmt.Errorf("error loading node configuration: %w", err)
	}
	httpClient, err := i.httpClientConfigManager.Load(ctx)
	if err != nil {
		return nil, fmt.Errorf("error loading http client configuration: %w", err)
	}
	triggerRetry, err := i.triggerRetryConfigManager.Load(ctx)
	if err != nil {
		return nil, fmt.Errorf("error loading trigger retry configuration: %w", err)
	}

	nodeRunners := make([]NodeRunner, 0, len(nodes))
	for _, n := range nodes {
		nodeRunner, err := i.initializeNode(ctx, n, httpClient, triggerRetry)
		if err != nil {
			logging.ErrorWithCtx(ctx, fmt.Sprintf("failed to initialize node: %s", n.Name), "error", err)
		} else {
			nodeRunners = append(nodeRunners, nodeRunner)
		}
	}

	return nodeRunners, nil
}

func (i *DefaultNodeInitializer) initializeNode(ctx context.Context, n *node.Node, client *httpclient.HttpClient, triggerRetry *retry.TriggerPolicies) (NodeRunner, error) {
	dispatcher := dispatch.NewEventDispatcher(i.eventStoreStore, i.eventCodec, i.transactionManager, []string{"event.SlotEvent", "event.SolanaBlockEvent"}, n.Subscription.AsyncProcessing)
	if err := i.addSharedTriggers(ctx, dispatcher, triggerRetry, n.Subscription.AsyncProcessing); err != nil {
		return nil, fmt.Errorf("error loading broadcaster routing: %w", err)
	}

	contractHelper := contracteventprocessor.NewContractEventDispatcherHelper(dispatcher)

	switch n.Type {
	case node.TypeSolana:
		return i.initializeSolanaNode(n, dispatcher, client, contractHelper, triggerRetry)
	case node.TypeEvm:
		fallthrough // TODO implement evm node initialization
	default:
		return nil, fmt.Errorf("unsupported node type: %s", n.Type)
	}
}

func (i *DefaultNodeInitializer) initializeSolanaNode(n *node.Node, dispatcher dispatch.Dispatcher, client *httpclient.HttpClient, contractHelper *contracteventprocessor.ContractEventDispatcherHelper, triggerRetry *retry.TriggerPolicies) (*DefaultNodeRunner, error) {
	switch n.Subscription.MethodConfiguration.Method() {
	case node.SubscriptionMethodPoll:
		blockInteractor, err := newSolanaBlockInteractor(n.Connection, client, n.Commitment)
		if err != nil {
			return nil, err
		}
		startSlotCalculator := subscription.NewSolanaStartSlotCalculator(n, blockInteractor, i.latestBlockStore)
		subscriber := subscription.NewSolanaPollSlotSubscriber(n, blockInteractor, dispatcher, startSlotCalculator, i.retryer, n.Connection.RetryConfiguration())

		i.addSolanaNodeSpecificTriggers(dispatcher, contractHelper, n.Commitment, n.Subscription.AsyncProcessing, blockInteractor, triggerRetry)
		i.addTrigger(dispatcher, triggerRetry, retry.TriggerNameSlotProcessor, slotprocessor.NewSlotProcessorPermanentTrigger(blockInteractor, dispatcher), n.Subscription.AsyncProcessing)
		return NewDefaultNodeRunner(n, subscriber, dispatcher, i.eventStoreStore, i.tracer, i.metricsRegistry), nil
	case node.SubscriptionMethodGrpc:
		txInteractor, err := i.transactionInteractorFactory.New(n)
		if err != nil {
			return nil, err
		}
		// Interface-typed so a node without backfill RPC passes a nil interactor, not a typed nil pointer
		var backfillBlockInteractor interactor.BlockInteractor
		if n.BackfillRpc != nil {
			blockInteractor, err := newSolanaBlockInteractor(n.BackfillRpc.Connection, client, n.Commitment)
			if err != nil {
				return nil, err
			}
			backfillBlockInteractor = blockInteractor
			// The backfill dispatches slot events, which the slot processor turns into block events
			i.addTrigger(dispatcher, triggerRetry, retry.TriggerNameSlotProcessor, slotprocessor.NewSlotProcessorPermanentTrigger(backfillBlockInteractor, dispatcher), n.Subscription.AsyncProcessing)
		}
		startSlotCalculator := subscription.NewSolanaStartSlotCalculator(n, backfillBlockInteractor, i.latestBlockStore)
		subscriber := subscription.NewSolanaGrpcTransactionSubscriber(n, txInteractor, dispatcher, i.filterConfigManager, startSlotCalculator, backfillBlockInteractor, i.latestBlockStore, i.retryer, n.Connection.RetryConfiguration())

		i.addSolanaNodeSpecificTriggers(dispatcher, contractHelper, n.Commitment, n.Subscription.AsyncProcessing, txInteractor, triggerRetry)
		return NewDefaultNodeRunner(n, subscriber, dispatcher, i.eventStoreStore, i.tracer, i.metricsRegistry), nil
	case node.SubscriptionMethodPubSub:
		fallthrough
	default:
		return nil, fmt.Errorf("unsupported subscription method: %s", n.Subscription.MethodConfiguration.Method())
	}
}

// addSharedTriggers wires the EventBroadcasterPermanentTrigger into dispatcher. Both it and its
// Router keep an in-memory configuration snapshot that Process/Match read without touching the
// configuration managers — each requires an explicit Reload to populate that snapshot at all
// (nothing else calls it), so without these two calls no broadcaster or filter would ever match.
func (i *DefaultNodeInitializer) addSharedTriggers(ctx context.Context, dispatcher dispatch.Dispatcher, triggerRetry *retry.TriggerPolicies, asyncProcessing bool) error {
	router := routing.NewEventRoutingService(i.broadcasterConfigManager, i.filterConfigManager)
	if err := router.Reload(ctx); err != nil {
		return fmt.Errorf("error loading broadcaster/filter routing configuration: %w", err)
	}

	broadcasterTrigger := trigger.NewEventBroadcasterPermanentTrigger(router, i.producers, i.broadcasterConfigConfigManager)
	if err := broadcasterTrigger.Reload(ctx); err != nil {
		return fmt.Errorf("error loading broadcaster configuration: %w", err)
	}

	i.addTrigger(dispatcher, triggerRetry, retry.TriggerNameEventBroadcaster, broadcasterTrigger, asyncProcessing)
	return nil
}

// addTrigger registers the trigger in the dispatcher.  Wraps t in a RetryablePermanentTrigger that uses the
// retry policy configured for name if async processing mode for the node is true.
func (i *DefaultNodeInitializer) addTrigger(dispatcher dispatch.Dispatcher, triggerRetry *retry.TriggerPolicies, name retry.TriggerName, t trigger.PermanentTrigger, asyncProcessing bool) {
	if asyncProcessing {
		dispatcher.AddTrigger(trigger.NewRetryablePermanentTrigger(name, t, i.retryer, triggerRetry.For(name)))
	} else {
		dispatcher.AddTrigger(t)
	}
}

// newSolanaBlockInteractor builds the RPC interactor for connection, wrapped
// with the connection's rate limit when it has one. Each call builds its own
// limiter, so every connection keeps its own budget.
func newSolanaBlockInteractor(connection common.Connection, client *httpclient.HttpClient, commitment common.Commitment) (interactor.BlockInteractor, error) {
	rpcInteractor, err := solana.NewSolanaRpcBlockInteractor(connection, client, commitment)
	if err != nil {
		return nil, err
	}
	rateLimit := connection.RateLimitConfiguration()
	if rateLimit == nil {
		return rpcInteractor, nil
	}
	// Checked here so a failed constructor's nil pointer is never returned as
	// a non-nil interactor.BlockInteractor
	rateLimited, err := solana.NewRateLimitedBlockInteractor(rpcInteractor, ratelimit.NewLimiter(rateLimit), rateLimit)
	if err != nil {
		return nil, err
	}
	return rateLimited, nil
}

func (i *DefaultNodeInitializer) addSolanaNodeSpecificTriggers(
	dispatcher dispatch.Dispatcher,
	contractHelper *contracteventprocessor.ContractEventDispatcherHelper,
	commitment common.Commitment,
	asyncProcessing bool,
	nodeInteractor interactor.Interactor,
	triggerRetry *retry.TriggerPolicies,
) {
	i.addTrigger(dispatcher, triggerRetry, retry.TriggerNameEventStore,
		trigger.NewEventStorePermanentTrigger[event.SolanaBlockEvent, event.SolanaTransactionEvent, event.SolanaContractEvent](
			getStore[event.SolanaBlockEvent, store.BlockEventStore[event.SolanaBlockEvent]](i.eventStores),
			getStore[event.SolanaTransactionEvent, store.TransactionEventStore[event.SolanaTransactionEvent]](i.eventStores),
			getStore[event.SolanaContractEvent, store.ContractEventStore[event.SolanaContractEvent]](i.eventStores),
			i.storeConfigManager,
		),
		asyncProcessing,
	)
	i.addTrigger(dispatcher, triggerRetry, retry.TriggerNameContractEventProcessor, contracteventprocessor.NewSolanaContractEventProcessorPermanentTrigger(i.filterConfigManager, i.d, contractHelper, commitment, i.metricsRegistry), asyncProcessing)
	i.addTrigger(dispatcher, triggerRetry, retry.TriggerNameLatestBlockStore, trigger.NewLatestBlockStorePermanentTrigger(
		i.latestBlockStore,
	), asyncProcessing)
	i.addTrigger(dispatcher, triggerRetry, retry.TriggerNameTransactionProcessor, transactionprocessor.NewSolanaTransactionProcessorPermanentTrigger(i.filterConfigManager, dispatcher, i.programErrorRegistryConfigManager, i.metricsRegistry), asyncProcessing)
	i.addTrigger(dispatcher, triggerRetry, retry.TriggerNameDynamicFilter, trigger.NewDynamicFilterPermanentTrigger[event.SolanaContractEvent](
		getStore[filter.Filter, store.FilterStore](i.filterStores),
		i.filterConfigManager,
		nodeInteractor,
		i.cache,
		i.transactionManager,
	), asyncProcessing)
}

func getStore[D any, S any](stores map[reflect.Type]any) S {
	return stores[reflect.TypeFor[D]()].(S)
}

var _ NodeInitializer = (*DefaultNodeInitializer)(nil)
