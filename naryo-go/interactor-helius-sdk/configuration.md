# Configuring `interactor-helius-sdk`

`interactor-helius-sdk` is an adapter module. It implements `core`'s
`interactor.TransactionInteractor` port on top of the
[Helius LaserStream SDK](https://github.com/helius-labs/laserstream-sdk), which streams
transactions from a Yellowstone gRPC endpoint. To use it, you declare a node whose subscription
method is `GRPC` and pass the module's interactor factory to `core` when wiring the application.

## 1. Node configuration

A `GRPC` node is declared under `nodes` like any other node. Its `subscription.method` is `GRPC`:

```yaml
naryo:
  nodes:
    - id: "00000000-0000-0000-0000-000000000001"
      name: "solana-grpc-node"
      type: "SOLANA"
      commitment: "${SOLANA_NODE_COMMITMENT:CONFIRMED}"
      connection:
        type: "HTTP"
        endpoint:
          # Your provider's Yellowstone gRPC endpoint.
          url: "${SOLANA_GRPC_URL}"
      subscription:
        method: "GRPC"
        token: "${SOLANA_GRPC_TOKEN}"
        bufferSize: 1000
```

| Key                                 | Type     | Required | Notes                                                                                                                                                                                                                                               |
|-------------------------------------|----------|----------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `connection.type`                   | `string` | yes      | Must be `HTTP`. A `WS` connection is rejected for a `GRPC` node.                                                                                                                                                                                    |
| `connection.endpoint.url`           | `string` | yes      | The gRPC endpoint the stream connects to. Must use the `http` or `https` scheme.                                                                                                                                                                    |
| `connection.rateLimit`              | object   | no       | Rejected for a `GRPC` node: the stream isn't request-based. Rate limit `backfillRpc.connection` instead.                                                                                                                                            |
| `subscription.method`               | `string` | yes      | Must be `GRPC`.                                                                                                                                                                                                                                     |
| `subscription.token`                | `string` | yes      | The provider's API key (sent as the gRPC `x-token`). Must be non-empty.                                                                                                                                                                             |
| `subscription.bufferSize`           | `int`    | yes      | Capacity of the in-memory buffer between the gRPC stream and naryo-go's subscriber, shared by transactions and slot updates. Must be `> 0`.                                                                                                         |
| `subscription.maxAccountsPerFilter` | `int`    | no       | Most addresses per transaction filter. `0` (default) sends them all in one filter. See [Account limits](#account-limits).                                                                                                                           |
| `subscription.checkpointInterval`   | duration | no       | How often the running stream records the slot it has reached as the node's latest slot. Unset or `0` uses `30s`; a negative value is rejected. See [Slot checkpoint](#slot-checkpoint).                                                             |
| `commitment`                        | `string` | no       | `UNCONFIRMED`, `CONFIRMED` (default), or `FINALIZED`. See [Commitment](#commitment).                                                                                                                                                                |

`subscription.interval`, `subscription.maxSlotRange` and `subscription.initialCursor` only apply to
`POLL` nodes and are ignored for a `GRPC` node.

### Account limits

The subscription asks for the transactions touching every address of the node's filters. Some
providers limit how many addresses one filter may list: QuickNode allows 10 on its Scale plan and 50
on Business. If a node has more addresses than that, the provider rejects the subscription. naryo-go
then logs `GRPC subscription rejected; if the provider limits pubkeys per filter, set
subscription.maxAccountsPerFilter`, with the node's address and filter counts, and keeps retrying.

Set `subscription.maxAccountsPerFilter` to the provider's limit to spread the addresses over several
filters of the same stream, at most that many each. A transaction matching several filters is still
delivered once. Leave it unset for providers without such a limit: some limit the number of filters
instead.

### Commitment

The node's `commitment` sets the commitment level requested on the stream:

| `commitment`  | Stream commitment |
|---------------|-------------------|
| `UNCONFIRMED` | `PROCESSED`       |
| `CONFIRMED`   | `CONFIRMED`       |
| `FINALIZED`   | `FINALIZED`       |

### Backfill RPC

A `GRPC` node with `commitment` `CONFIRMED` (the default) or `FINALIZED` must declare a `backfillRpc`:
the JSON-RPC endpoint naryo-go reads slots from when they're too old for the gRPC server to replay
(see [Gap recovery](#gap-recovery)).

> **A replay window is required.** `backfillRpc` only covers the slots *before* the gRPC server's
> replay window, so it's only used when the server has one. If the server reports no replay window,
> naryo-go never calls the backfill: every subscription (on start, after a restart or a crash, and
> on each resubscribe after a stream error) starts at the current tip, and every slot between the
> last processed one and the tip is lost. A warning is logged each time. The server has no replay
> window:
>
> - **Yellowstone gRPC with replay disabled.** Keeping a replay window is part of the plugin's
>   configuration on the validator; without it, the server only streams from the tip.
> - **Surfpool with the Yellowstone plugin**
>   ([`docker/surfpool-yellowstone`](../docker/surfpool-yellowstone/Dockerfile), used by the
>   [quickstart](../docs/tutorials/naryo_quickstart.md)). It never has one, so it's fine for local
>   development but not for testing gap recovery.
> - **Yellowstone right after it starts**, even with replay enabled. Until its window holds a slot,
>   it reports `18446744073709551615` (`u64::MAX`) as its first available slot, which naryo-go
>   treats as no window. A subscription made in that time starts at the tip.
>
> Helius LaserStream, and Yellowstone gRPC on a validator with replay enabled, have one.

```yaml
      backfillRpc:
        connection:
          type: "HTTP"
          endpoint:
            url: "${SOLANA_RPC_URL:http://127.0.0.1:8899}"
          retry:
            initialDelay: 1s
            maxDelay: 30s
            multiplier: 2.0
        subscription:
          method: "POLL"
          interval: 1s
```

| Key                                   | Type       | Required | Notes                                                                                  |
|---------------------------------------|------------|----------|----------------------------------------------------------------------------------------|
| `backfillRpc.connection.type`         | `string`   | yes      | Must be `HTTP`.                                                                        |
| `backfillRpc.connection.endpoint.url` | `string`   | yes      | The Solana JSON-RPC endpoint. It must keep the history of the gaps to recover.         |
| `backfillRpc.connection.retry`        | object     | yes      | Same keys and rules as a node's `connection.retry`.                                    |
| `backfillRpc.connection.rateLimit`    | object     | no       | The backfill endpoint's RPC quota. See [Rate limiting](../docs/concepts.md#rate-limiting). |
| `backfillRpc.subscription.method`     | `string`   | yes      | Must be `POLL`.                                                                        |
| `backfillRpc.subscription.interval`   | `duration` | yes      | How long to wait before checking again when a slot isn't available yet. Must be `> 0`. |
| `backfillRpc.subscription.maxSlotRange` | `uint64` | no       | Widest slot range listed per `getBlocks` call. `1`–`500000`, default `500000`.         |

`backfillRpc` has no `commitment`: it reads at the node's commitment. It's only accepted on a `GRPC`
node, and the configuration fails to load when:

- a `POLL` or `PUBSUB` node declares one;
- a `GRPC` node with `commitment` `CONFIRMED` or `FINALIZED` doesn't declare one;
- a `GRPC` node with `commitment: UNCONFIRMED` declares one: Solana's `getBlock` doesn't support a
  commitment below `confirmed`, so an `UNCONFIRMED` node must leave it out.

Errors in it are reported with a `backfillRpc:` prefix.

## 2. What the subscription receives

A `GRPC` node streams **individual transactions**, not blocks. Each streamed transaction is
dispatched as a `RAW_TRANSACTION` event, which the contract event and transaction processors then
match against the node's filters, exactly as they do for transactions in a polled block. Persistence
and broadcasting are unchanged.

The stream is filtered server-side by account. When the subscription starts, naryo-go loads the
filters for that node and subscribes to every transaction touching at least one of their addresses:

- for an event filter: its `contractAddress` and the addresses in its specification;
- for a transaction filter: the entries in its `value` list.

Vote transactions are excluded. Both successful and failed transactions are streamed, and the
transaction filters' statuses then decide which ones match. If none of the node's filters has an
address, the subscription isn't started and a warning is logged.

The stream also carries a **slot update** for every slot reached at the node's commitment, in order
with the transactions: a slot's update comes after its transactions. Slot updates aren't
dispatched; they drive the [slot checkpoint](#slot-checkpoint).

## 3. Runtime behaviour

- **Start point.** Every subscription, at startup or after an error, starts with
  [gap recovery](#gap-recovery), which picks where the stream starts.
- **Errors.** The Helius SDK's own reconnection is disabled, so any stream error, including a dropped
  connection, is reported to naryo-go right away. naryo-go then processes the transactions already
  in its buffer, closes the stream and subscribes again. Resubscriptions follow the node's
  `connection.retry` and never stop while the node is down (see
  [Retries](../docs/concepts.md#retries)). An error during gap recovery, including a failed
  backfill, counts as a failed attempt. The backfill itself retries with
  `backfillRpc.connection.retry`.
- **Filter changes.** The addresses are loaded when the stream subscribes and reloaded only on a
  resubscription. A filter added afterwards (in the database, or created from a dynamic filter
  template) is matched against streamed transactions right away. A filter created from a dynamic
  filter template also updates the running stream: once it's saved, the stream's addresses are
  replaced with those of all the node's filters, without reconnecting. Its addresses are only
  streamed from that moment on. Transactions that touched them earlier, including any between the
  event that created the filter and the update, aren't replayed. If the stream isn't running at
  that moment (the node started with no filter addresses, the stream is between retries, or
  [gap recovery](#gap-recovery) is backfilling before subscribing), the stream isn't updated and
  this is only logged at debug level. The filter is still saved, and its addresses are streamed
  from the next subscription on. Filters added in any other way (e.g. directly in the database)
  aren't streamed until the next resubscription.
  - **Latest block.** The [slot checkpoint](#slot-checkpoint) records the slot the stream has reached 
  as the node's latest block, and every backfilled block is recorded too. Streamed transactions don't record it.

### Gap recovery

Before subscribing, naryo-go compares the node's latest recorded slot (L) with the first slot the
gRPC server can still replay (F), and picks one of these paths:

| Situation                                       | What happens                                                                                                                                                               |
|-------------------------------------------------|----------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| No recorded slot (first run)                    | The stream starts at the current tip.                                                                                                                                      |
| L is inside the replay window                   | The stream replays from L. L itself is replayed because it may have been only partly processed.                                                                            |
| L is just before the window (L = F - 1)         | The stream replays from F. Nothing is missing.                                                                                                                             |
| L is before the window, with a `backfillRpc`    | Slots L to F-1 are read over RPC, one block at a time, then the check runs again, since the window keeps moving. Once L is inside the window, the stream replays as above. |
| L is before the window, without a `backfillRpc` (only an `UNCONFIRMED` node) | The stream replays from F. Slots L+1 to F-1 are lost, and a warning with the range is logged.                                                                              |
| The server reports no replay window¹            | The stream starts at the current tip, and a warning is logged. Slots after L are not recovered, even with a `backfillRpc`.                                                 |

¹ Also when it reports an empty one: Yellowstone reports `18446744073709551615` (`u64::MAX`) as the
first available slot while its replay window is enabled but holds no slot yet, e.g. right after it
starts.

Recovery requires a gRPC server with a **replay window** (see [Backfill RPC](#backfill-rpc)). Yellowstone gRPC on a real validator with
replay enabled, and Helius LaserStream, have one. Surfpool with the Yellowstone plugin
([`docker/surfpool-yellowstone`](../docker/surfpool-yellowstone/Dockerfile), used by the
[quickstart](../docs/tutorials/naryo_quickstart.md)) has none, so against it every subscription
starts at the current tip. It also streams nothing at `CONFIRMED` or `FINALIZED`.

Backfilled blocks go through the same processing as polled ones, and each block it finds is recorded
as the latest block, so a backfill interrupted by an error or a restart resumes from the last
recorded block. The backfill always reads L again, like the replay, since resuming is inclusive. A completed backfill counts as reaching
its last slot even when the last slots were skipped and so recorded no block. Transactions keep
their slot order: the stream only starts once every slot before its first one has been backfilled.
At the replay boundary, the same transaction can be delivered twice: downstream processing must
tolerate duplicates.

### Slot checkpoint

The running stream records the slot it has reached, less a safety margin, as L, so a restart
resumes close to where the stream stopped instead of at the last matching transaction, even after
hours without one. A slot's update normally arrives after its transactions, so once naryo-go has
handled it, every transaction up to that slot has been processed (sync) or stored in the event store
(async). The checkpoint:

- records the latest slot reached every `subscription.checkpointInterval`, only when it changed,
  and once more when the stream ends (an error, failed processing or a shutdown). It is the only
  writer of a `GRPC` node's L, and only moves it up;
- records 31 slots before the slot reached, because the server can send a slot's update slightly
  before an earlier slot's transaction (seen on Helius when a replay starts near the tip). With
  `commitment: UNCONFIRMED` it keeps 31 more, as a processed slot can still be forked away;
- gives each write at most one `checkpointInterval` (5 seconds when the stream ends), so a slow
  database can't hold up the stream; a failed write is logged and the next one tries again;
- runs only while the subscription works, in sync and async processing alike. If processing a
  transaction fails (or panics), the final write records at most the slot before it, so the next
  subscription replays it.

A restart replays the margin plus, after a crash, up to one `checkpointInterval` of slots. At the
replay start, the same transaction can be delivered twice.

Known limits:

- The margin assumes a slot's update is never more than 31 slots ahead of an earlier slot's
  transaction. A transaction received after a later slot update is still processed, and logged as
  a warning; if a periodic write had already passed it, a crash before it is processed could skip
  it.
- A stream that stalls without an error (the connection stays alive but no data arrives) delivers
  no slot updates either, so L stops, but the stall itself isn't detected. Dead connections are
  detected by stream errors and gRPC keepalive only.
- On shutdown the final write is best effort: the database may already be closing.

## 4. Wiring

The module exposes a factory that implements `core`'s `interactor.Factory[interactor.TransactionInteractor]`
port. Pass it to `coresetup.Setup`, as `server/cmd/server/main.go` does:

```go
coreModule, err := coresetup.Setup(
    configManagers,
    interactor.NewHeliusSdkInteractorFactory(),
    persistenceGormModule.LatestBlockStore,
    persistenceGormModule.EventStores,
    persistenceGormModule.FilterStores,
    []broadcast.Producer{broadcasterHttpModule.HttpBroadcasterProducer},
)
```

`core` asks the factory for one interactor per `GRPC` node at startup.
