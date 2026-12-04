# Getting Started with naryo-go

Welcome to naryo-go! This guide will walk you through the first steps to get naryo-go up and
running.

There are two ways to use naryo-go:

1. **Docker (Easiest)**: Run the naryo-go reference server in a Docker container.
2. **Go library (Advanced)**: Import `core` and the adapters you need directly into your own Go
   program. This gives you maximum control but requires manual wiring: naryo-go doesn't have a
   Spring Boot-style autoconfiguration layer the way the Java original does.

## 1. Running naryo-go with Docker

The fastest way to see it running is the Docker-based quickstart:

- [Naryo-go Quickstart: Solana](./tutorials/naryo_quickstart.md)

For a production-shaped setup, `server`'s own Docker Compose stack
([`docker-compose.yml`](../docker-compose.yml) at the repo root) brings up `naryo-server` alongside
Postgres and (for local development) a [surfpool](https://github.com/solana-foundation/surfpool)
Solana node with the Yellowstone gRPC plugin (built from
[`docker/surfpool-yellowstone`](../docker/surfpool-yellowstone/Dockerfile)). It serves JSON-RPC on
port 8899, which the default config polls, and Yellowstone gRPC on port 10000, which the
quickstart streams from:

```bash
make compose-up
```

Configuration is a YAML file (`CONFIG_PATH` env var) merged over `server`'s embedded default
(`server/cmd/server/resources/application.yml`). See
[`examples/quickstart/application.yaml`](../examples/quickstart/application.yaml) for a complete,
annotated example: nodes, filters, broadcasting, and store configuration all live under a single
`naryo:` root key.

naryo-go doesn't have a dedicated configuration reference doc yet (the Java original documents
every option per node/filter/broadcaster/persistence backend); `core/infrastructure/config`'s
`mapstructure`-tagged Go types are the source of truth in the meantime.

## 2. Using naryo-go as a Go library (Advanced)

`core`, `broadcaster-http`, `broadcaster-kafka`, `broadcaster-rabbitmq`, `persistence-gorm`,
`cache-go-cache` and `interactor-helius-sdk` are ordinary Go modules. Nothing about them requires
running as the `server` binary. `server/cmd/server/main.go` is itself the reference example of
this: strip away its flag parsing and health endpoints (see
[Observability § Embedding](observability.md#embedding)), and what's left is just calling exported
constructors from those modules:

```go
// 0. Optional: metrics. Set an OpenTelemetry meter before coresetup.Setup, and share one
// registry between persistence-gorm and core (see Observability § Embedding). Pass a nil
// registry to both to disable metrics.
metrics.SetDefaultMeter(otel.GetMeterProvider().Meter("my-service"))
metricsRegistry := metrics.NewRegistry()

// 1. Set up persistence first: it provides a filter source for the config managers.
err := persistencegormsetup.Migrate(ctx, applicationYAML, "naryo")
persistenceGormModule, err := persistencegormsetup.Setup(ctx, applicationYAML, "naryo", metricsRegistry)

// 2. Load configuration and build the core module's config managers, backed by a cache.
c := cache.NewGoCache(make(map[string]time.Duration))
configManagers, err := coresetup.SetupConfigManagers(ctx, applicationYAML, "naryo",
    []sourceprovider.FilterSourceProvider{persistenceGormModule.GormFilterSourceProvider}, c)

// 3. Set up whichever broadcasters you want.
broadcasterKafkaModule, err := broadcasterkafkasetup.Setup(ctx, applicationYAML, "naryo", configManagers.BroadcasterConfigConfigManager)
broadcasterHttpModule, err := broadcasterhttpsetup.Setup(ctx, configManagers.HttpClientConfigManager, configManagers.BroadcasterConfigConfigManager)

// 4. Wire core against those adapters. The Helius SDK interactor factory serves GRPC nodes;
// POLL nodes don't use it.
coreModule, err := coresetup.Setup(
    configManagers,
    interactor.NewHeliusSdkInteractorFactory(),
    c,
    persistenceGormModule.TransactionManager,
    persistenceGormModule.LatestBlockStore,
    persistenceGormModule.EventStoreStore,
    persistenceGormModule.EventStores,
    persistenceGormModule.FilterStores,
    []broadcast.Producer{broadcasterHttpModule.HttpBroadcasterProducer, broadcasterKafkaModule.KafkaBroadcasterProducer},
    metricsRegistry,
    otel.GetTracerProvider().Tracer("my-service"),
)

// 5. Optional: register health checks, then serve coreModule.HealthRegistry.RunAllChecks
// however suits your program. Then start core.
coreModule.HealthRegistry.Register(persistencegormhealthchecks.NewDatabaseChecker("database", persistenceGormModule.SqlDB))
err = coreModule.Bootstrapper.Start(ctx)

// 6. At shutdown, first stop naryo by cancelling the ctx passed to Start, then release each
// adapter's connections. Close(ctx) is safe to call twice and on a nil module; ctx only bounds
// RabbitMQ's close handshake.
cancel() // the CancelFunc of the ctx passed to Start
err = errors.Join(
    broadcasterHttpModule.Close(shutdownCtx),
    broadcasterKafkaModule.Close(shutdownCtx),
    persistenceGormModule.Close(shutdownCtx),
)
```

Cancelling the ctx stops every node at once, without waiting for the block it is processing, so
that block's writes or publishes may fail once its adapter is closed. That's safe: on start-up each
node resumes at its last stored slot, so a slot cut off half-way is processed again. The `server`
binary does all of this on SIGINT/SIGTERM, closing the adapters within 10 seconds.

(See `server/cmd/server/main.go` for the real, complete version, including the OpenTelemetry SDK
setup, one subscription health check per node, and handling each step's error.) You could swap in
your own `broadcast.Producer`, cache or persistence adapter here instead of the shipped ones.
`coresetup.Setup` does need a transaction manager, a latest-block store, an event store store and
filter stores, so a persistence adapter (shipped or your own) is required. It's just Go, wired by
hand.

> **This isn't runnable from outside this repo yet.** naryo-go's modules aren't published: their
> module paths (`gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/...`) point at this private
> repository, so `go get`ting them into an external project doesn't work today. Embedding is
> architecturally supported (this repo's own `server` module is proof, since it's just an importer
> of the other modules), but naryo-go needs to be published somewhere resolvable (publicly, or via a
> module proxy your project has access to) before an external Go project can depend on it this way.

## Next Steps

Now that you have naryo-go running, here are some resources to help you continue your journey:

- **[Tutorials](./tutorials/index.md)**: See naryo-go capture and broadcast a real Solana event,
  end-to-end.
- **[Concepts](./concepts.md)**: Learn the vocabulary: Node, Filter, Event, Broadcaster,
  Persistence.
- **[Architecture](./architecture.md)**: Understand naryo-go's layers and functional data flow,
  and how it compares to the Java original.
- **[Observability](./observability.md)**: Health endpoints, metrics, and OpenTelemetry exporters.
