# Configuring `broadcaster-rabbitmq`

`broadcaster-rabbitmq` is an adapter module: it implements `core`'s `broadcast.Producer` port by
publishing events to a RabbitMQ exchange. Configuring it means two things: pointing it at your
RabbitMQ broker, and declaring a `RABBITMQ` broadcaster configuration entry (which carries the
exchange) so the core can route broadcasters to it.

## 1. Broker connection

The module reads its own `rabbitmq:` section, under the same root property (typically `naryo`) as
the rest of the application config:

```yaml
naryo:
  rabbitmq:
    host: "${RABBITMQ_HOST:localhost}"
    port: ${RABBITMQ_PORT:5672}
    virtualHost: "${RABBITMQ_VHOST:/}"
    username: "${RABBITMQ_USERNAME:guest}"
    password: "${RABBITMQ_PASSWORD:guest}"
    tls:
      enabled: false
```

| Key             | Type     | Required | Notes                                                                                                              |
|-----------------|----------|----------|--------------------------------------------------------------------------------------------------------------------|
| `host`          | `string` | yes      | Broker hostname or IP. Must be non-empty. Also used as the TLS `ServerName` when TLS is enabled.                   |
| `port`          | `int`    | yes      | Must be between `1` and `65535`.                                                                                   |
| `virtualHost`   | `string` | no       | Defaults to `/` when empty.                                                                                        |
| `username`      | `string` | yes      | Must be non-empty.                                                                                                 |
| `password`      | `string` | yes      | Must be non-empty.                                                                                                 |
| `tls.enabled`   | `bool`   | no       | Defaults to `false`. When `true` the module connects over `amqps://` instead of `amqp://`.                         |
| `tls.algorithm` | `string` | no       | Minimum TLS version: `TLSv1.2` or `TLSv1.3`. Defaults to `TLSv1.2` when TLS is enabled. Must **not** be set while TLS is disabled. |

The whole `rabbitmq:` section is mandatory once the module is set up: if it's missing, startup fails
with `rabbitmq module's configuration not provided`.

## 2. Broadcaster configuration entry

Separately from the broker connection above, `core`'s generic `broadcasting.configuration`
list needs at least one entry of `type: "RABBITMQ"` for any `broadcasting.broadcasters` entry
to route to this module. Unlike Kafka, this entry carries an adapter-specific property: the
exchange to publish to.

```yaml
naryo:
  broadcasting:
    configuration:
      - id: "00000000-0000-0000-0000-000000000001"
        type: "RABBITMQ"
        destination:
          exchange: "naryo.events"
    broadcasters:
      - id: "00000000-0000-0000-0000-000000000002"
        configurationId: "00000000-0000-0000-0000-000000000001"
        target:
          type: "CONTRACT_EVENT"
          destinations:
            - "contract-events"
```

Under `broadcasting.configuration`:

| Key                    | Type     | Required | Notes                                                    |
|------------------------|----------|----------|----------------------------------------------------------|
| `id`                   | `uuid`   | yes      | Referenced by broadcasters through `configurationId`.    |
| `type`                 | `string` | yes      | Must be `RABBITMQ`.                                      |
| `destination.exchange` | `string` | yes      | Exchange every message from this configuration goes to. Must be non-empty. |

The exchange is **not** declared by the module: it must already exist on the broker (with whatever
type and bindings you need, typically a `topic` exchange). Messages are published with
`mandatory: false`, so a message whose routing key matches no binding is silently dropped by
the broker.

You can declare several `RABBITMQ` configurations (each with its own `id` and exchange) to publish
different broadcasters to different exchanges; they all share the single broker connection from
section 1.

### Routing keys

Under `broadcasting.broadcasters`, `target.destinations` are **routing key prefixes**, not exchanges
or queues. For each destination the producer publishes to the configuration's exchange with routing
key `<destination>.<key>`, where `<key>` depends on the event:

| Event                                   | Routing key                                 |
|-----------------------------------------|---------------------------------------------|
| Block                                   | `<destination>.<slot>`                      |
| Transaction                             | `<destination>.<signature>`                 |
| Contract event (any target but `FILTER`) | `<destination>.<eventName>.<programId>`     |
| Contract event via a `FILTER` target    | `<destination>.<programId>`                 |

With the example above, a contract event `Transfer` emitted by program `TokenkegQfeZyiNwAJbNbGKPFXCWuBvf9Ss623VQ5DA`
is published to `naryo.events` with routing key
`contract-events.Transfer.TokenkegQfeZyiNwAJbNbGKPFXCWuBvf9Ss623VQ5DA`, so a queue bound with
`contract-events.#` (or `contract-events.Transfer.*`) receives it.

The resulting routing key must be dot-separated words made of `[A-Za-z0-9_-]`, at most 255 bytes.
This is checked at publish time, not at startup, so a destination such as `/events` or
`contract events` only fails when the first event is published to it.
