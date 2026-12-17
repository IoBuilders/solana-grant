# Observability

The reference `server` exposes two health endpoints and exports logs, traces and metrics through
the [OpenTelemetry](https://opentelemetry.io) SDK. Metrics and traces are off unless you pick an
exporter. This page covers what each signal reports, how to turn it on, and how to wire it when
embedding naryo-go as a library.

- [Health endpoints](#health-endpoints)
- [OpenTelemetry setup](#opentelemetry-setup)
- [Metrics](#metrics)
- [Embedding](#embedding)

## Health endpoints

Both endpoints are served on `server.port` (`SERVER_PORT`, default `8060`) and only answer `GET`.

| Endpoint             | Purpose   | Runs the checks | Responses                                                          |
|----------------------|-----------|-----------------|--------------------------------------------------------------------|
| `GET /health/check`  | Liveness  | No              | Always `200`, empty body, as long as the process serves HTTP.      |
| `GET /health/status` | Readiness | Yes             | `200` when every check is `UP`, `503` when any is `DOWN`, JSON body. |

Use `/health/check` for a liveness probe: a failing database or a stalled node never makes it fail,
so the orchestrator doesn't restart the process for an outage a restart can't fix. Use
`/health/status` for readiness and alerting.

### `/health/status` response

```json
{
  "status": "DOWN",
  "timestamp": "2026-11-30T12:00:00.123456Z",
  "checks": {
    "database": {
      "status": "UP",
      "responseTime": "1.23ms"
    },
    "solana-local-subscription": {
      "status": "DOWN",
      "responseTime": "850µs",
      "error": "block/slot not updated for 2m3.4s, exceeds threshold of 1m0s"
    }
  }
}
```

- `status` is `UP` only if every check is `UP`; with no checks registered it is `UP`.
- `checks` is keyed by check name; `error` is omitted for an `UP` check.
- Checks run concurrently, under the request's context, so a client that disconnects cancels them.

### Checks registered by `server`

| Name                       | One per | `DOWN` when                                                                                                                         |
|----------------------------|---------|-------------------------------------------------------------------------------------------------------------------------------------|
| `database`                 | server  | Pinging Postgres fails.                                                                                                             |
| `<node name>-subscription` | node    | The node has no latest slot stored yet, reading it fails, or it hasn't advanced for longer than `server.health.subscriptionThreshold`. |

The subscription check reads the node's **latest slot** row, the same one used to resume after a
restart (see [Persistence](concepts.md#persistence)). Its `updated_at` changes only when the slot
moves forward, so a node that keeps writing the same slot still counts as stalled. That makes the
check catch a gRPC stream that hangs without an error, which the subscription can't detect on its
own (see [interactor-helius-sdk § Slot checkpoint](../interactor-helius-sdk/configuration.md#slot-checkpoint)).

What advances the latest slot depends on how the node subscribes:

- **`POLL` nodes**: every processed block.
- **`GRPC` nodes**: the slot checkpoint, every `subscription.checkpointInterval` (default `30s`).

### Configuration

```yaml
naryo:
  server:
    port: "${SERVER_PORT:8060}"
    health:
      subscriptionThreshold: 1m
      checkTimeout: 1s
```

| Property                                | Default | Description                                                                                                                                           |
|-----------------------------------------|---------|-------------------------------------------------------------------------------------------------------------------------------------------------------|
| `server.health.subscriptionThreshold`   | `1m`    | How long a node's latest slot may go without advancing before its check is `DOWN`. For a `GRPC` node, keep it well above `subscription.checkpointInterval`, or the check will flap between writes. |
| `server.health.checkTimeout`            | `1s`    | How long `/health/status` waits for its checks. A check still running when it expires is reported `DOWN` with `context deadline exceeded`. `0` or negative disables the timeout. |

## OpenTelemetry setup

`server` configures the OpenTelemetry SDK at startup from the standard `OTEL_*` environment
variables, using the contrib
[`autoexport`](https://pkg.go.dev/go.opentelemetry.io/contrib/exporters/autoexport) package to pick
each signal's exporter. Every variable can also be set in YAML under `naryo.otel`; at startup the
YAML values are copied into the matching environment variables. The embedded default maps each key
to its variable, as below.

| Signal  | Exporter variable (default)     | Notes                                                                                                         |
|---------|---------------------------------|---------------------------------------------------------------------------------------------------------------|
| Logs    | `OTEL_LOGS_EXPORTER` (`none`)    | Logs always go to stdout, formatted by `logging.level` / `logging.format`. Setting an exporter adds a second destination. |
| Traces  | `OTEL_TRACES_EXPORTER` (`none`)  |                                                                                                               |
| Metrics | `OTEL_METRICS_EXPORTER` (`none`) | `prometheus` serves a `/metrics` endpoint on `OTEL_EXPORTER_PROMETHEUS_HOST`:`OTEL_EXPORTER_PROMETHEUS_PORT`. |

The values accepted for each exporter (such as `otlp`, `console`, `prometheus` or `none`) and their
defaults are the ones `autoexport` documents.

Common variables (YAML key under `naryo.otel` in brackets):

| Variable                                                    | YAML key                       |
|-------------------------------------------------------------|--------------------------------|
| `OTEL_SERVICE_NAME`                                         | `service.name`                 |
| `OTEL_RESOURCE_ATTRIBUTES`                                  | `resource.attributes`          |
| `OTEL_EXPORTER_OTLP_ENDPOINT` / `_PROTOCOL` / `_HEADERS` / `_INSECURE` | `global.*`          |
| `OTEL_EXPORTER_OTLP_{LOGS,TRACES,METRICS}_ENDPOINT` (and `_PROTOCOL`, `_HEADERS`, `_INSECURE`) | `{logs,traces,metrics}.*` |
| `OTEL_METRIC_EXPORT_INTERVAL` (milliseconds)                | `metrics.interval`             |
| `OTEL_EXPORTER_PROMETHEUS_HOST` / `_PORT`                   | `metrics.prometheusHost` / `metrics.prometheusPort` |

For example, to scrape metrics with Prometheus:

```bash
OTEL_SERVICE_NAME=naryo
OTEL_METRICS_EXPORTER=prometheus
OTEL_EXPORTER_PROMETHEUS_HOST=0.0.0.0
OTEL_EXPORTER_PROMETHEUS_PORT=9464
```

Or to push all three signals to an OTLP collector:

```bash
OTEL_SERVICE_NAME=naryo
OTEL_EXPORTER_OTLP_ENDPOINT=http://otel-collector:4318
OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf
OTEL_LOGS_EXPORTER=otlp
OTEL_TRACES_EXPORTER=otlp
OTEL_METRICS_EXPORTER=otlp
```

## Metrics

Besides the metrics below, `server` also starts the OpenTelemetry Go **runtime** and **host**
instrumentation (memory, GC, goroutines, CPU, and so on).

| Name                                                  | Type                | Unit        | Attributes                       |
|-------------------------------------------------------|---------------------|-------------|----------------------------------|
| `naryo.events`                                        | Counter             | `{event}`   | `nodeId`, `eventName`, `success` |
| `naryo.failures`                                      | Counter             | `{failures}` | `failureType`                    |
| `naryo.solana.subscription.last_slot_update.timestamp` | Histogram (float64) | `s`         | `nodeId`                         |

Exporters may rename these. Prometheus, for example, replaces the dots with underscores and adds
suffixes for the unit and for counters (`_total`).

### `naryo.events`

Counts events that were dispatched successfully, so an event whose dispatch fails isn't counted.

| Source                 | `eventName`                                   | `success`                                                                 |
|------------------------|-----------------------------------------------|---------------------------------------------------------------------------|
| Contract event         | The event name in the matching filter's event specification (e.g. `MintDeployed`) | not set                                                                   |
| Transaction            | `Transaction`                                 | `true` if the transaction succeeded on chain, `false` if it failed         |

A transaction is counted once, however many transaction filters it matches. Block events aren't
counted.

### `naryo.failures`

Only nodes with `subscription.asyncProcessing: true` record this metric. With async processing,
each event is saved to the event store, and a background worker runs it through each of its
consumers (the triggers: storing, broadcasting, processing). The counter goes up by one each time
a consumer ends up `FAILED` for an event, either because it returned an error after its
[retries](concepts.md#retries) ran out or because it panicked. `failureType` is always `event` for
now.

Synchronous nodes don't record it because their subscriber uses an infinite retry policy.

### `naryo.solana.subscription.last_slot_update.timestamp`

Recorded each time a node's latest slot actually advances. The value is the Unix time of that
update, in seconds, and `nodeId` is the node's ID. A write that doesn't move the slot forward
records nothing, so the value stops growing when the node stalls. The `/health/status` subscription
check reads the same signal from the database.

Because the value is a timestamp, the useful aggregation is the maximum per node, not a rate or a
percentile. For example, to alert when a node hasn't advanced for 2 minutes, compare the current
time with the latest recorded value.

## Embedding

When you embed naryo-go instead of running `server`, you build these pieces yourself. Follow
`server/cmd/server/main.go`:

- **Metrics**: set the meter with `metrics.SetDefaultMeter(...)` **before** calling
  `coresetup.Setup`. Create one `metrics.NewRegistry()` and pass the same registry to both
  `persistencegormsetup.Setup` and `coresetup.Setup`. Core registers its instruments on that registry,
  and persistence-gorm reads the slot histogram from it. If no meter is set, or the registry is
  `nil`, no metrics are registered or recorded.
- **Health**: `coresetup.Setup` returns a `CoreModule` with an empty `HealthRegistry`. Register the
  checks you want (`persistencegormhealthchecks.NewDatabaseChecker`,
  `corehealthchecks.NewSubscriptionChecker`, or your own `health.Checker`) and serve
  `HealthRegistry.RunAllChecks(ctx)` however suits your program.
