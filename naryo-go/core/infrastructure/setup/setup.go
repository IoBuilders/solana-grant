package coresetup

import (
	"context"
	"reflect"
	"slices"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/broadcast"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/cache"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/configurationmanager"
	configurationmapperregistry "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/configurationmapper"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/db"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/interactor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/node"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/observability/health"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/observability/metrics"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/retry"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/sourceprovider"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/store"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/broadcaster"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/decoder"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter/solana"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/infrastructure/config"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/infrastructure/decoder/solana"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/infrastructure/dispatch"
	"go.opentelemetry.io/otel/trace"
)

type ConfigManagers struct {
	NodeConfigManager                 configurationmanager.NodeConfigurationManager
	BroadcasterConfigManager          configurationmanager.BroadcasterConfigurationManager
	BroadcasterConfigConfigManager    configurationmanager.BroadcasterConfigurationConfigurationManager
	FilterConfigManager               configurationmanager.FilterConfigurationManager
	HttpClientConfigManager           configurationmanager.HttpClientConfigurationManager
	TriggerRetryConfigManager         configurationmanager.TriggerRetryConfigurationManager
	StoreConfigManager                configurationmanager.StoreConfigurationManager
	ProgramErrorRegistryConfigManager configurationmanager.ProgramErrorRegistryConfigurationManager
}

type CoreModule struct {
	Bootstrapper   node.Bootstrapper
	ConfigManagers *ConfigManagers
	HealthRegistry *health.Registry
}

func SetupConfigManagers(ctx context.Context, applicationYml string, rootProperty string, filterSourceProviders []sourceprovider.FilterSourceProvider, c cache.Cache) (*ConfigManagers, error) {
	envProperties, err := config.LoadConfig[config.EnvironmentProperties](ctx, applicationYml, rootProperty)
	if err != nil {
		return nil, err
	}

	envNodeSourceProvider := config.NewEnvNodeSourceProvider(envProperties)
	nodeConfigManager := configurationmanager.NewDefaultNodeConfigurationManager([]sourceprovider.NodeSourceProvider{envNodeSourceProvider})

	envBroadcasterSourceProvider := config.NewEnvBroadcasterSourceProvider(envProperties)
	broadcasterConfigManager := configurationmanager.NewDefaultBroadcasterConfigurationManager([]sourceprovider.BroadcasterSourceProvider{envBroadcasterSourceProvider})

	envBroadcasterConfigSourceProvider := config.NewEnvBroadcasterConfigurationSourceProvider(envProperties)
	broadcasterConfigMapperRegistry := configurationmapperregistry.NewBaseConfigurationMapperRegistry[broadcaster.Configuration]()
	broadcasterConfigConfigManager := configurationmanager.NewDefaultBroadcasterConfigurationConfigurationManager([]sourceprovider.BroadcasterConfigurationSourceProvider{envBroadcasterConfigSourceProvider}, broadcasterConfigMapperRegistry)

	envFilterSourceProvider := config.NewEnvFilterSourceProvider(envProperties)
	filterConfigManager := configurationmanager.NewDefaultFilterConfigurationManagerCache(slices.Concat(filterSourceProviders, []sourceprovider.FilterSourceProvider{envFilterSourceProvider}), c)

	envHttpClientSourceProvider := config.NewEnvHttpClientSourceProvider(envProperties)
	httpClientConfigManager := configurationmanager.NewDefaultHttpClientConfigurationManager([]sourceprovider.HttpClientSourceProvider{envHttpClientSourceProvider})

	envTriggerRetrySourceProvider := config.NewEnvTriggerRetrySourceProvider(envProperties)
	triggerRetryConfigManager := configurationmanager.NewDefaultTriggerRetryConfigurationManager([]sourceprovider.TriggerRetrySourceProvider{envTriggerRetrySourceProvider})

	storeSourceProvider := config.NewEnvStoreSourceProvider(envProperties)
	storeConfigManager := configurationmanager.NewDefaultStoreConfigurationManager([]sourceprovider.StoreSourceProvider{storeSourceProvider})

	envProgramErrorRegistrySourceProvider := config.NewEnvProgramErrorRegistrySourceProvider(envProperties)
	programErrorRegistryConfigManager := configurationmanager.NewDefaultProgramErrorRegistryConfigurationManager([]sourceprovider.ProgramErrorRegistrySourceProvider{envProgramErrorRegistrySourceProvider})

	return &ConfigManagers{
		NodeConfigManager:                 nodeConfigManager,
		BroadcasterConfigManager:          broadcasterConfigManager,
		BroadcasterConfigConfigManager:    broadcasterConfigConfigManager,
		FilterConfigManager:               filterConfigManager,
		HttpClientConfigManager:           httpClientConfigManager,
		TriggerRetryConfigManager:         triggerRetryConfigManager,
		StoreConfigManager:                storeConfigManager,
		ProgramErrorRegistryConfigManager: programErrorRegistryConfigManager,
	}, nil
}

func Setup(configManagers *ConfigManagers, interactorFactory interactor.Factory[interactor.TransactionInteractor], c cache.Cache, transactionManager db.TransactionManager, latestBlockStore store.LatestBlockStore, eventStoreStore store.EventStoreStore, eventStores map[reflect.Type]any, filterStores map[reflect.Type]any, producers []broadcast.Producer, metricsRegistry *metrics.Registry, tracer trace.Tracer) (*CoreModule, error) {
	d := decoder.Registry{}
	d[solana.StrategyAnchor] = solanadecoder.NewAnchorDecoder()
	d[solana.StrategySplNative] = solanadecoder.SplNativeDecoder{}

	retryer := retry.NewCustomRetryer()

	nodeLifeCycle := node.NewDefaultNodeLifecycle()

	// Register on the caller's registry: adapters built before core (e.g.
	// persistence-gorm's latest block store) hold the same registry and read
	// their metrics from it. A nil registry means metrics are disabled.
	if metrics.DefaultMeter() != nil && metricsRegistry != nil {
		if err := setupMetrics(metricsRegistry); err != nil {
			return nil, err
		}
	}

	nodeInitializer := node.NewDefaultNodeInitializer(
		configManagers.NodeConfigManager,
		configManagers.BroadcasterConfigManager,
		configManagers.BroadcasterConfigConfigManager,
		configManagers.FilterConfigManager,
		configManagers.HttpClientConfigManager,
		configManagers.TriggerRetryConfigManager,
		configManagers.StoreConfigManager,
		configManagers.ProgramErrorRegistryConfigManager,
		producers, d, interactorFactory, retryer, c, transactionManager, latestBlockStore, eventStoreStore, eventcodec.NewJSONCodec(), eventStores, filterStores, tracer, metricsRegistry)

	bootstrapper := node.NewDefaultBootstrapper(nodeInitializer, nodeLifeCycle)

	return &CoreModule{
		ConfigManagers: configManagers,
		Bootstrapper:   bootstrapper,
		HealthRegistry: health.NewRegistry(),
	}, nil
}
func setupMetrics(registry *metrics.Registry) error {
	//Events counter
	counter, err := metrics.Counter(metrics.EventsMetricCounter, "Total events sent", "{event}")

	if err != nil {
		return err
	}
	if err = registry.RegisterCounter(metrics.EventsMetricCounter, counter); err != nil {
		return err
	}

	//Failures counter
	failuresCounter, err := metrics.Counter(metrics.FailuresMetricCounter, "Total failures", "{failures}")

	if err != nil {
		return err
	}
	if err = registry.RegisterCounter(metrics.FailuresMetricCounter, failuresCounter); err != nil {
		return err
	}

	// Gauge for latest slot
	histogram, err := metrics.Gauge(metrics.LastSlotUpdateMetricGauge, "Unix timestamp of the last slot advance persisted by the subscription", "s")

	if err != nil {
		return err
	}

	if err = registry.RegisterGauge(metrics.LastSlotUpdateMetricGauge, histogram); err != nil {
		return err
	}
	return nil
}
