# Architecture

This document provides a high-level overview of naryo-go's architecture and the main runtime
components.

## Layers and modules

naryo-go is a multi-module Go workspace (`go.work`), split into libraries and one runnable
binary:

| Module | Role |
|---|---|
| `core` | Domain model + application ports. Framework-agnostic: connects to nodes, applies filters, decodes on-chain data, and produces normalized events. |
| `broadcaster-http` | Adapter implementing `core`'s broadcast port over HTTP. |
| `broadcaster-kafka` | Adapter implementing `core`'s broadcast port over Kafka. See [its configuration](../broadcaster-kafka/configuration.md). |
| `broadcaster-rabbitmq` | Adapter implementing `core`'s broadcast port over RabbitMQ. See [its configuration](../broadcaster-rabbitmq/configuration.md). |
| `persistence-gorm` | Adapter implementing `core`'s store ports over GORM/Postgres, with Atlas-managed migrations. |
| `interactor-helius-sdk` | Adapter implementing `core`'s `interactor.TransactionInteractor` port with the Helius LaserStream SDK: streams transactions from a Yellowstone gRPC endpoint for `GRPC` nodes. See [its configuration](../interactor-helius-sdk/configuration.md). |
| `server` | The microservice binary (`server/cmd/server`). Loads YAML/env configuration and wires `core` + `persistence-gorm` + `broadcaster-http` + `interactor-helius-sdk` together. This is the only runnable artifact. |

Inside `core`, the layering is hexagonal-ish:

- `core/domain/<aggregate>`: the domain model (`node`, `filter`, `event`, `broadcaster`, `store`,
  `decoder`, `block`, ...), free of infrastructure concerns.
- `core/app/<port>`: application-layer ports and orchestration (`subscription`, `dispatch`,
  `trigger`, `routing`, `broadcast`, `store`, `configurationmanager`, ...) that the domain is
  driven through.
- `core/infrastructure`: concrete implementations bound to real infrastructure, such as the
  Solana RPC client, the Anchor/Borsh decoder, and YAML/env-driven configuration loading.
- `broadcaster-http`, `broadcaster-kafka`, `broadcaster-rabbitmq`, `persistence-gorm`, and
  `interactor-helius-sdk` implement `core`'s ports (`dispatch.Dispatcher` producers, `store.*EventStore`,
  `interactor.TransactionInteractor`) as adapters. They depend on `core`, never the reverse. The
  gRPC dependencies (LaserStream SDK, `grpc`) live in `interactor-helius-sdk`, not in `core`.

This mirrors the Java original's Core / Persistence integrations / Broadcasters split, minus the
pieces that don't apply yet. See [Compared to the Java original](#compared-to-the-java-original).

## Functional data flow

```mermaid
flowchart TD
    Subscriber["subscription.SolanaPollSlotSubscriber<br/>POLL node: polls the node for new slots"]
    GrpcSubscriber["subscription.SolanaGrpcTransactionSubscriber<br/>GRPC node: streams transactions<br/>via interactor-helius-sdk"]
    SlotTrigger["trigger/slotprocessor<br/>slot → block/transaction data"]
    BlockTrigger["trigger/contracteventprocessor<br/>decodes contract events (Anchor/Borsh)<br/>against configured event filters"]
    TxTrigger["trigger/transactionprocessor<br/>matches transactions<br/>against configured transaction filters"]
    StoreTrigger["EventStorePermanentTrigger<br/>persists block/tx/contract-event data"]
    BroadcastTrigger["EventBroadcasterPermanentTrigger<br/>routes matched events to<br/>configured broadcasters"]
    Store[(persistence-gorm<br/>Postgres)]
    HTTP["broadcaster-http<br/>destination endpoint"]

    Subscriber -->|SlotEvent| SlotTrigger
    SlotTrigger -->|BlockEvent| BlockTrigger
    SlotTrigger -->|BlockEvent| TxTrigger
    GrpcSubscriber -->|RawTransactionEvent| BlockTrigger
    GrpcSubscriber -->|RawTransactionEvent| TxTrigger
    BlockTrigger -->|ContractEvent| StoreTrigger
    TxTrigger -->|TransactionEvent| StoreTrigger
    BlockTrigger -->|ContractEvent| BroadcastTrigger
    TxTrigger -->|TransactionEvent| BroadcastTrigger
    StoreTrigger --> Store
    BroadcastTrigger --> HTTP
```

Every stage above is a `trigger.Trigger` registered on the same `dispatch.Dispatcher`
(`core/app/dispatch`): a trigger doesn't call the next one directly, it dispatches the event it
produced, and the dispatcher fans it out to every registered trigger again. This is why a trigger
that needs to dispatch further events lives in its own `core/app/trigger/<name>` subpackage
(`slotprocessor`, `contracteventprocessor`, `transactionprocessor`) rather than depending on a narrower
interface to avoid an import cycle with `core/app/dispatch`.

1. **Subscription**: depends on the node's subscription method.
   - `POLL`: `core/app/subscription`'s poll subscriber reads new slots from the Solana node, lists the
     ones that have a block (`getBlocks`), and dispatches a `SlotEvent` for each of those.
   - `GRPC`: the gRPC subscriber streams individual transactions, server-side filtered to the
     addresses of the node's filters, through `interactor-helius-sdk`, and dispatches a
     `RawTransactionEvent` for each one. There's no slot or block event on this path.
2. **Slot processing** (`POLL` only): `core/app/trigger/slotprocessor` turns a slot into its
   block/transaction data and dispatches a `BlockEvent`.
3. **Filtering & decoding**: `core/app/trigger/contracteventprocessor` decodes contract event payloads
   (via `core/domain/decoder`, implemented in `core/infrastructure/decoder/solana` for
   Anchor/Borsh) against the node's configured event filters (`core/domain/filter`).
   `core/app/trigger/transactionprocessor` matches transactions against transaction filters the
   same way. Both accept either a `BlockEvent` or a `RawTransactionEvent`, so everything from here
   on is the same for `POLL` and `GRPC` nodes.
4. **Persistence** (optional): the store trigger persists matched block/transaction/contract-event
   data through `core/app/store`'s ports, backed by `persistence-gorm`.
5. **Broadcasting**: the broadcaster trigger routes matched events (via `core/app/routing`, by
   broadcaster target, `CONTRACT_EVENT` or `TRANSACTION`) to every configured `broadcast.Producer`,
   backed by `broadcaster-http`.

Unlike the Java original, there's no separate "Confirmation Management" or "Enrichment & Event
Router" stage yet. See below.

## Deployment models

- **Reference server**: `server` is the reference runnable binary. Build and run it as a Docker
  Compose stack (Postgres + a local Solana RPC node for development).
- **Embedded library**: `core`, `broadcaster-http`, `persistence-gorm`, and `interactor-helius-sdk`
  are ordinary Go modules, and nothing about them is tied to `server`. `server/cmd/server/main.go`
  *is* the reference example of embedding: it does its own flag parsing and exposes the
  [health endpoints](observability.md#health-endpoints), but the actual wiring is just calling exported constructors
  (`coresetup.SetupConfigManagers`, `persistencegormsetup.Setup`, `broadcasterhttpsetup.Setup`,
  `interactor.NewHeliusSdkInteractorFactory`, `coresetup.Setup`,
  `coreModule.Bootstrapper.Start(ctx)`). Any Go program can call the same functions the same way.

Unlike Java's Spring Boot integration (`spring-core`), there's no autoconfiguration/YAML-parsing
layer doing this wiring for you. It's closer to Java's "Core Library (Advanced)" mode, where you
wire the pieces yourself. And unlike Java's published Maven/Gradle artifacts, naryo-go's modules
aren't published anywhere yet: their module paths
(`gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/...`) point at this private repo, so `go get`ting
them from outside this repo doesn't work today. Embedding is architecturally supported, but
requires this repo to be published (publicly, or via a resolvable module proxy) first.

## Compared to the Java original

naryo-go is a Go port of [Naryo](https://github.com/LF-Decentralized-Trust-labs/Naryo), scoped to
what's been ported so far:

- **Chains**: Solana only. The Java original also supports Ethereum-compatible (EVM) chains and
  Hedera; naryo-go doesn't have those node types, filters, or decoders yet.
- **Broadcasters**: HTTP, Kafka, and RabbitMQ adapters exist, but the reference `server` only
  wires HTTP. To broadcast to Kafka or RabbitMQ, embed their modules (see
  [Getting Started](getting_started.md#2-using-naryo-go-as-a-go-library-advanced)).
- **Persistence**: GORM/Postgres only. The Java original also ships a MongoDB integration.
- **Confirmation & invalidation**: not yet implemented. naryo-go's contract events carry a
  Solana commitment-level status (see [Concepts](concepts.md#event)), but naryo-go doesn't count
  block confirmations after the fact or invalidate an already-broadcast event on a reorg the way
  the Java original does.
- **Dynamic configuration API**: not yet implemented. Broadcasters are configured at startup
  (YAML/env) only. Filters can also be read from the database and created at runtime from dynamic
  filter templates (see [Concepts](concepts.md#filter)), but there's no API to manage them. The
  Java original also supports managing filters and broadcasters at runtime via a REST API.
- **Embedding**: architecturally supported (see [Deployment models](#deployment-models) above),
  but naryo-go's modules aren't published anywhere yet, so nothing outside this repo can `go get`
  them today.

For configuration details see
[`examples/quickstart/application.yaml`](../examples/quickstart/application.yaml) and
`core/infrastructure/config`; naryo-go doesn't have a dedicated configuration guide yet the way the
Java original does.
