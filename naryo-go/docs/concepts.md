# Concepts

This page explains the core concepts you will encounter when using naryo-go.

## Node

Represents a connection to a blockchain endpoint: a Solana RPC node. A deployment may define
multiple nodes.

Each node has a **commitment**: the confirmation level the chain is read at. Its values are
chain-neutral, `UNCONFIRMED`/`CONFIRMED`/`FINALIZED` (Solana's `processed`/`confirmed`/`finalized`),
and it defaults to `CONFIRMED`.

Each node also has a **subscription method**: how new on-chain data reaches naryo-go.

- **`POLL`**: naryo-go polls the node's RPC endpoint for new slots at a fixed interval, lists the
  slots in that range that have a block (`getBlocks`), and fetches only those blocks, so skipped
  slots cost nothing. Each poll lists at most `subscription.maxSlotRange` slots (default and maximum
  500,000), so a node that is far behind catches up over several polls. It doesn't support the
  `UNCONFIRMED` commitment, since `getBlock` and `getBlocks` need at least `confirmed`.
- **`GRPC`**: naryo-go streams individual transactions from a Yellowstone gRPC endpoint, filtered
  server-side to the addresses in the node's filters. It needs an API token and a buffer size. On
  its first run it starts at `subscription.initialCursor`, or at the current tip of the chain when
  that's unset; afterwards it resumes from the last processed slot. See
  [`interactor-helius-sdk` configuration](../interactor-helius-sdk/configuration.md).
  Not losing events across restarts and reconnections requires a gRPC server with a replay window;
  a `backfillRpc` alone isn't enough (see
  [Backfill RPC](../interactor-helius-sdk/configuration.md#backfill-rpc)).

## Filter

A filter describes which on-chain data should be captured. Two kinds exist:

- **Event filter**: matches contract events, by scope (e.g. an Anchor program's `EMIT_CPI`
  events) and a chain-specific specification (program address + event signature). Contract
  events are only emitted from successful transactions, so an event filter takes no status.
- **Transaction filter**: matches transactions by identifier and status: the transaction's
  outcome, `SUCCESS` and/or `FAILED` (both if omitted). Use it with `FAILED` to capture failed
  transactions. Statuses are not commitment levels; commitment is configured on the node.

Filters come from configuration (YAML/env) and, with `persistence-gorm`, from the database.
They're re-read whenever a block or transaction is processed, so a filter added to the database
takes effect without a restart.

An event filter can also carry **dynamic filter templates** (`dynamicFilters`). When the event
filter matches a contract event, naryo-go builds a new event or transaction filter from each
template, taking its addresses from the event's parameters (by 0-based parameter position), and
saves it to the database. An event template of `CONTRACT` scope names the program it targets
with a fixed `contractAddress`, which it must set; one of `GLOBAL` scope must not.

`GLOBAL` scope is not supported by the `ANCHOR` and `SPL_NATIVE` strategies, on event filters
and event templates alike: those filters must use `CONTRACT` scope and name the program they
target.

By default an `ANCHOR` filter's `accountAddress` restricts matches to instructions that list that
account. That doesn't work for events emitted with `emit_cpi!`: the inner instruction carrying the
event holds only the program's event authority, not the accounts of the instruction that emitted
it. For those, set `addressParameterPosition` on the specification: the event's own parameter at
that 0-based position (a `PUBLIC_KEY` or `STRING`) must then equal `accountAddress`, and the
instruction's accounts are no longer inspected. `addressParameterPosition` requires `accountAddress`
(in a template, `accountAddressPosition`), since it only says where to look for that address. In a
template, `accountAddressPosition` reads the address from the event that matched the parent filter,
while `addressParameterPosition` is where the event the built filter matches carries it. For example, to follow the `Issued` events of each
mint reported by a `MintDeployed` event:

```yaml
dynamicFilters:
  - type: "EVENT"
    name: "issued"
    scope: "CONTRACT"
    contractAddress: "<mint program>"
    specification:
      strategy: "ANCHOR"
      source: "EMIT_CPI"
      signature: "Issued(address,address,address,uint64)"
      accountAddressPosition: 0      # the mint, in MintDeployed
      addressParameterPosition: 0    # the mint, in Issued
```

A filter created this way applies to blocks and transactions processed
after it's saved, not to the one that created it. On a `GRPC` node, its addresses are also added
to the running stream at that moment (see
[`interactor-helius-sdk/configuration.md`](../interactor-helius-sdk/configuration.md#3-runtime-behaviour)).

## Event

The normalized representation of a captured occurrence that matched a filter. It may include:

- Event type (`CONTRACT`, `TRANSACTION`, `BLOCK`)
- Node ID
- Parameters (decoded arguments for contract events)
- Transaction and block context (signatures, slot numbers)
- Commitment: for contract events, the commitment level it was observed at, taken from the
  node's configuration (`UNCONFIRMED`/`CONFIRMED`/`FINALIZED`). Filters don't constrain it.

A `GRPC` node also produces an internal `RAW_TRANSACTION` event for every streamed transaction,
before any filter is applied. It's only used to feed the filtering stage (and to record the
node's latest slot). It is never broadcast or persisted itself: what reaches your destinations
and the database is still the `CONTRACT`/`TRANSACTION` events derived from it.

## Broadcaster

Responsible for delivering events to a destination. naryo-go ships HTTP (`broadcaster-http`),
Kafka (`broadcaster-kafka`) and RabbitMQ (`broadcaster-rabbitmq`) broadcasters; the reference
`server` wires the HTTP one. A broadcaster references a destination configuration and a target:
the kind of event (contract event or transaction) routed to a given path.

## Persistence

Storage for durability and replay. naryo-go currently ships a GORM/Postgres integration
(`persistence-gorm`). Which ingested data is stored (block/transaction/contract-event data, the
latest processed block) is configured per node through store features; dynamically created
filters and filter sync state are stored in the database as well. `core` needs a persistence
adapter to run: it always takes a latest-block store and a filter store.

## Runtime model

At runtime, naryo-go:

1. Connects to configured nodes
2. Polls for new slots (`POLL` nodes) or receives streamed transactions (`GRPC` nodes)
3. Applies filters and decodes data into events
4. Optionally persists matched events
5. Broadcasts matched events to one or more destinations

For configuration details see
[`examples/quickstart/application.yaml`](../examples/quickstart/application.yaml).

### Processing modes

Each step of the pipeline (slot processing, filtering and decoding, storing, broadcasting, dynamic
filters) is a trigger, and every dispatched event is first saved to the **event store**: the event
itself, plus one **consumer** per trigger that has to process it. A consumer is `PENDING`,
`PROCESSING`, `SUCCEEDED` or `FAILED`. How consumers are run is chosen per node with
`subscription.asyncProcessing`.

**Synchronous (`asyncProcessing: false`, the default).** The dispatcher runs the event's consumers
right away, one after the other. Each runs in the same database transaction as marking it
`SUCCEEDED`: a new one, or the caller's when the event was dispatched from inside another
trigger. A trigger that dispatches further events (the slot processor dispatching a block, the
contract event processor dispatching contract events) runs them inline too. So a slot or
transaction is fully processed, in order, before the next one starts.

- `retry.triggers` isn't used: each trigger runs once per delivery.
- If a trigger fails, the dispatch fails and the error goes back to the node's subscriber, which
  retries with `connection.retry`, without limit: a `POLL` node re-reads the same slot range, and a
  `GRPC` node resubscribes from its last checkpoint, which needs a gRPC server with a replay window
  (see [Backfill RPC](../interactor-helius-sdk/configuration.md#backfill-rpc)). On redelivery the
  event is found in the event store and the consumers that already `SUCCEEDED` are skipped, so
  only the failed trigger and those after it run again.
- No event is skipped: the node stays on the failing event until it succeeds.

**Asynchronous (`asyncProcessing: true`).** The dispatcher only saves the event and its `PENDING`
consumers, and returns: the subscriber moves on straight away. Two background workers do the
rest:

- **Event store worker** (`eventStore`). Every `interval`, it claims up to `batchSize` `PENDING`
  consumers, oldest first, marks them `PROCESSING`, and runs each one's trigger in its own
  goroutine. Claiming skips locked rows, so several instances can share the same database. Each
  trigger is retried with its `retry.triggers` policy, and stopped after `executionTimeout` if one
  is set. A trigger that succeeds marks its consumer `SUCCEEDED`. One that runs out of retries,
  or panics, marks it `FAILED`, records the error on it, logs it, and increments the
  [`naryo.failures`](observability.md#naryofailures) metric.
- **Janitor** (`janitor`). Every `interval`, it resets to `PENDING` the consumers that have been
  `PROCESSING` for longer than `threshold`, e.g. because the instance stopped mid-run, so the event
  store worker picks them up again.

`FAILED` is final: neither worker picks a `FAILED` consumer up again, so it stays in the event
store until it's reset to `PENDING` by hand. A consumer failing doesn't affect the event's other
consumers, nor any other event. Consumers run concurrently, so events aren't processed in order.
Both `eventStore` and `janitor` are required when `asyncProcessing` is `true`, and a node without
them is rejected at startup:

```yaml
nodes:
  - # ...
    subscription:
      # ...
      asyncProcessing: true
    eventStore:
      interval: 1s   # > 0
      batchSize: 100 # > 0
    janitor:
      interval: 1m   # > 0
      threshold: 5m  # > 0
```

### Retries

naryo-go retries at two levels, both with exponential backoff:

- **Subscriber.** A node's subscriber retries a failed RPC call (`getSlot`, `getBlocks`, a gRPC
  stream) with the delays of the node's `connection.retry`; a `GRPC` node's backfill uses
  `backfillRpc.connection.retry`. `connection.retry` has no `maxRetries`: a subscriber that runs
  out of retries stops for good, so it always retries for as long as the node is down. A panic in
  the subscriber is logged with its stack trace and doesn't stop it either: after `maxDelay` the
  subscription starts again where it was.
- **Triggers.** Each step that processes an event (fetching a block, decoding, storing,
  broadcasting, updating dynamic filters) is retried with `retry.triggers`: `default` applies to
  every trigger, and an entry named after a trigger (`slotProcessor`, `transactionProcessor`,
  `contractEventProcessor`, `eventStore`, `latestBlockStore`, `eventBroadcaster`, `dynamicFilter`)
  overrides it for that trigger. Each level sets only the keys it overrides; the built-in values are
  `maxRetries: 5`, `initialDelay: 1s`, `maxDelay: 30s` and `multiplier: 2.0`. These policies
  apply only to nodes with `subscription.asyncProcessing: true`: a trigger that runs out of
  retries marks its consumer of the event `FAILED` in the event store. A synchronous node doesn't
  retry triggers: a failing trigger fails the dispatch, and the subscriber's own retry delivers the
  event again. See [Processing modes](#processing-modes).

A trigger's `maxRetries` is the number of attempts, the first one included, so `maxRetries: 3`
means up to 3 attempts. It must be at least `1`, and both delays at least `1s`; anything else is
rejected at startup.

### Rate limiting

An HTTP node `connection`, and a `GRPC` node's `backfillRpc.connection`, can declare the RPC quota of
their provider under `rateLimit`. Each connection gets its own limit, so nodes sharing a provider key
must split it between them by hand.

```yaml
        rateLimit:
          retryAfterHeader: "${SOLANA_RPC_RETRY_AFTER_HEADER:}"
          retryAfterHeaderFormat: "${SOLANA_RPC_RETRY_AFTER_FORMAT:seconds}"
          retryAfterMultiplier: 1.0
          buckets:
            - name: "BLOCKS"
              requestsPerMinute: 300
              methods: ["getBlock", "getBlocks"]
            - name: "DEFAULT"
              requestsPerMinute: ${SOLANA_RPC_RPM:0}
              matchAll: true
```

- **Buckets.** Each bucket is a budget of `requestsPerMinute` (`0` means unlimited) shared by the
  RPC methods it lists, or by every method with `matchAll: true`; it takes exactly one of the two.
  Buckets are checked in order and the first one matching a method applies, so a method can be in
  only one bucket and a `matchAll` bucket must be the last one. A method no bucket matches isn't
  limited, and neither is a `rateLimit` without buckets. Bucket names must be unique.
- **Retry-after header.** `retryAfterHeader` names the header of a `429` response that says when the
  provider's limit resets, read as `seconds` to wait or as a `unix-timestamp`
  (`retryAfterHeaderFormat`, default `seconds`). `retryAfterMultiplier` stretches that wait as a
  safety margin: at least `1`, default `1`.
- **Restrictions.** `rateLimit` is rejected on a `WS` connection and on a `GRPC` node's own
  connection, whose stream isn't request-based.

The rate limit is validated at startup, and any rule above that is broken stops naryo-go. At runtime
it applies to every RPC call the connection makes (`getSlot`, `getBlocks`, `getBlock`):

- A call is checked against its bucket before it's sent. Over budget, it waits until the bucket has
  capacity and is then sent, so catching up after downtime never exceeds the limit. The wait doesn't
  count as a retry attempt, and the slot is never skipped.
- A `429` from the provider is fed back to the bucket. With the configured header, the bucket is
  blocked until the reset (stretched by the multiplier) and the call is retried then. Without it, the
  bucket's burst is drained and the call waits while it refills at its configured rate.
- A `429` that leaves nothing to wait on, because the method's bucket is unlimited or no bucket
  matches it, and there's no header, fails the call like any other error: the caller's retry policy
  applies.

A node without `rateLimit` makes its calls as soon as it needs them.

## Compared to the Java original

naryo-go's contract event `Commitment` reflects the node's configured commitment level
(`UNCONFIRMED`/`CONFIRMED`/`FINALIZED`, mapping to Solana's `processed`/`confirmed`/`finalized`),
set once when the event is captured. It's not the same as the Java original's **Confirmation and
invalidation** concept, which counts block confirmations after the fact and can invalidate an
already-broadcast event if a reorg drops it. naryo-go doesn't retroactively revisit or invalidate
an event once emitted. See
[Architecture](architecture.md#compared-to-the-java-original) for the full list of what's ported
so far.
