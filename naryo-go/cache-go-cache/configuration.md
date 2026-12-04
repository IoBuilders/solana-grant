# Configuring `cache-go-cache`

`cache-go-cache` is an adapter module. It implements `core`'s `cache.Cache` port on top of
[go-cache](https://github.com/patrickmn/go-cache), an in-memory key/value store with per-entry
expiration. To use it, you create a `GoCache` with `NewGoCache` and pass it to `core` when wiring the
application.

The module has no YAML configuration: everything is set in code through `NewGoCache`'s arguments.

## 1. Instantiation

```go
import "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/cache-go-cache/infrastructure/cache"

c := cache.NewGoCache(map[string]time.Duration{
    "filter-domain": 30 * time.Second,
})
```

| Argument | Type                       | Required | Notes                                                                                        |
|----------|----------------------------|----------|----------------------------------------------------------------------------------------------|
| `ttls`   | `map[string]time.Duration` | yes      | Time to live per key prefix. May be empty or `nil`, in which case no entry expires. See [TTLs](#ttls). |

### TTLs

`core` builds cache keys as `<key>` or `<key>::<args>` (see `cache.CacheKeySeparator`). The TTL of
an entry is looked up by the part before the first `::`, so a single `ttls` entry covers every key
sharing that prefix.

| `ttls` value for the prefix  | Expiration                          |
|------------------------------|-------------------------------------|
| absent from the map          | never; the entry stays until it's deleted |
| `0`                          | never                               |
| `cache.NoExpiration` (`-1`)  | never                               |
| `> 0`                        | that long after the entry is set    |

An expired entry is no longer returned by `Get`. Its memory is reclaimed by a cleanup that runs every
60 minutes (`DefaultCleanupInterval`).

## 2. Runtime behaviour

- **Scope.** The cache lives in the process memory. It isn't shared between instances and is empty
  after a restart.
- **Errors.** `Get` returns an error for a missing or expired key, which `core` treats as a miss.
  `Set` and `Delete` never fail.
- **Shared values.** Values are stored and returned as-is, not copied: every caller receives the
  same slice, so callers must not modify it.

## 3. Wiring

`NewGoCache` returns a `*GoCache`, which implements `core`'s `cache.Cache` port. Pass the same
instance to both `coresetup.SetupConfigManagers` and `coresetup.Setup`, as
`server/cmd/server/main.go` does, so the trigger that clears entries works on the cache the
configuration managers read from:

```go
c := cache.NewGoCache(make(map[string]time.Duration))

configManagers, err := coresetup.SetupConfigManagers(
    ctx,
    defaultConfigYAML,
    rootProperty,
    []sourceprovider.FilterSourceProvider{persistenceGormModule.GormFilterSourceProvider},
    c,
)

coreModule, err := coresetup.Setup(
    configManagers,
    interactor.NewHeliusSdkInteractorFactory(),
    c,
    persistenceGormModule.LatestBlockStore,
    persistenceGormModule.EventStores,
    persistenceGormModule.FilterStores,
    []broadcast.Producer{broadcasterHttpModule.HttpBroadcasterProducer},
)
```
