package trigger

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/google/uuid"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/cache"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/logging"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/configurationmanager"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/db"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/interactor"
	appstore "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/store"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
)

// DynamicFilterPermanentTrigger builds and persists the filters described by
// the DynamicFilters of the EventFilter that captured a contract event. The
// parent filter is resolved through the event's FilterID; a contract event
// whose filter carries no DynamicFilters is ignored.
//
// The filters of one event are saved all or nothing: if any template fails
// to build, none is saved, and the built ones are saved in a single
// FilterStore.SaveAll call. Built filters get an ID derived from the parent,
// the template and the addresses they resolved (see filter.DynamicFilter),
// and saving an already stored ID is a no-op, so processing the same event
// again is idempotent.
//
// Filters are loaded once per block, so a filter built while a block is
// being processed only takes effect from the next block: events it would
// match within the same block are not captured.
//
// The filters cache is evicted only once the saved filters are visible: after
// the commit of the transaction ctx carries, or right away when it carries
// none. Evicting before the commit would let a reload, which reads outside
// that transaction (for instance the broadcaster's, for this same event),
// cache the filter list without the new filters for good.
//
// When the node's interactor is a TransactionInteractor (gRPC nodes), the
// subscription is then updated with the addresses of all the node's filters,
// unless the built filters add none. New addresses are only watched from
// that moment on, with no replay. Without an active subscription (e.g. while
// the subscriber backfills before subscribing) nothing is updated: the saved
// filters are picked up when the subscriber next subscribes.
type DynamicFilterPermanentTrigger[C event.ContractEvent] struct {
	filterStore         appstore.FilterStore
	filterConfigManager configurationmanager.FilterConfigurationManager
	interactor          interactor.Interactor
	cache               cache.Cache
	transactionManager  db.TransactionManager
}

func NewDynamicFilterPermanentTrigger[C event.ContractEvent](
	filterStore appstore.FilterStore,
	filterConfigManager configurationmanager.FilterConfigurationManager,
	nodeInteractor interactor.Interactor,
	cache cache.Cache,
	transactionManager db.TransactionManager,
) *DynamicFilterPermanentTrigger[C] {
	return &DynamicFilterPermanentTrigger[C]{
		filterStore:         filterStore,
		filterConfigManager: filterConfigManager,
		interactor:          nodeInteractor,
		cache:               cache,
		transactionManager:  transactionManager,
	}
}

// Process builds one filter per DynamicFilter of e's parent filter and
// saves them all at once, then updates the node's subscription addresses.
// If any template fails to build, Process returns that error and saves
// nothing.
func (t *DynamicFilterPermanentTrigger[C]) Process(ctx context.Context, e event.Event) error {
	contractEvent, ok := e.(C)
	if !ok || contractEvent.FilterID() == uuid.Nil {
		return nil
	}

	parent, nodeAddresses, err := t.loadNodeFilters(ctx, contractEvent)
	if err != nil {
		return fmt.Errorf("dynamic filter trigger: failed to load filters: %w", err)
	}
	if parent == nil || len(parent.DynamicFilters()) == 0 {
		return nil
	}

	built := make([]filter.Filter, 0, len(parent.DynamicFilters()))
	for _, dynamicFilter := range parent.DynamicFilters() {
		f, err := dynamicFilter.MapToFilter(parent.ID(), contractEvent.NodeID(), contractEvent.Parameters())
		if err != nil {
			return fmt.Errorf(
				"dynamic filter trigger: failed to build dynamic filter %s of filter %s: %w",
				dynamicFilter.Name(), parent.ID(), err,
			)
		}
		built = append(built, f)
	}
	if err := t.filterStore.SaveAll(ctx, built); err != nil {
		return fmt.Errorf("dynamic filter trigger: failed to save dynamic filters of filter %s: %w", parent.ID(), err)
	}
	if err := t.evictFiltersCacheAfterCommit(ctx); err != nil {
		return err
	}
	if err := t.updateSubscription(ctx, nodeAddresses, built); err != nil {
		if errors.Is(err, interactor.ErrNoActiveSubscription) {
			logging.DebugWithCtx(ctx, "No active subscription to update, the next subscription loads the new filters", "node", contractEvent.NodeID())
			return nil
		}
		return fmt.Errorf(
			"dynamic filter trigger: failed to update subscription addresses of node %s: %w",
			contractEvent.NodeID(), err,
		)
	}
	return nil
}

func (t *DynamicFilterPermanentTrigger[C]) evictFiltersCacheAfterCommit(ctx context.Context) error {
	evict := func() error {
		return cache.Evict(ctx, t.cache, func() error { return nil }, configurationmanager.CacheKey)
	}
	tx := t.transactionManager.TransactionValue(ctx)
	if tx == nil {
		if err := evict(); err != nil {
			return fmt.Errorf("dynamic filter trigger: failed to evict filters cache: %w", err)
		}
		return nil
	}
	tx.AfterCommit(func() {
		if err := evict(); err != nil {
			logging.ErrorWithCtx(ctx, "dynamic filter trigger: failed to evict filters cache after commit", "error", err)
		}
	})
	return nil
}

// Supports reports whether e is a contract event of kind C.
func (t *DynamicFilterPermanentTrigger[C]) Supports(e event.Event) bool {
	_, ok := e.(C)
	return ok
}

// loadNodeFilters returns the EventFilter of e's node identified by e's
// FilterID, or nil if there is none, along with the set of addresses of all
// the filters of e's node.
func (t *DynamicFilterPermanentTrigger[C]) loadNodeFilters(ctx context.Context, e C) (*filter.EventFilter, map[string]struct{}, error) {
	filters, err := t.filterConfigManager.Load(ctx)
	if err != nil {
		return nil, nil, err
	}
	var parent *filter.EventFilter
	addresses := make(map[string]struct{})
	for _, f := range filters {
		if f.NodeID() != e.NodeID() {
			continue
		}
		for _, address := range f.Addresses() {
			addresses[address] = struct{}{}
		}
		if f.ID() != e.FilterID() {
			continue
		}
		if eventFilter, ok := f.(*filter.EventFilter); ok {
			parent = eventFilter
		}
	}
	return parent, addresses, nil
}

// updateSubscription sets the subscription addresses of a TransactionInteractor
// to nodeAddresses plus the addresses of built. Nothing is sent when built adds
// no address, or when the interactor has no subscription (BlockInteractor).
func (t *DynamicFilterPermanentTrigger[C]) updateSubscription(ctx context.Context, nodeAddresses map[string]struct{}, built []filter.Filter) error {
	switch t.interactor.Type() {
	case interactor.TypeBlock:
		return nil
	case interactor.TypeTransaction:
		transactionInteractor, ok := t.interactor.(interactor.TransactionInteractor)
		if !ok {
			return fmt.Errorf("interactor of type %s is not a transaction interactor", t.interactor.Type())
		}
		return updateTransactionsAddresses(ctx, transactionInteractor, nodeAddresses, built)
	default:
		return fmt.Errorf("unsupported interactor type: %s", t.interactor.Type())
	}
}

func updateTransactionsAddresses(
	ctx context.Context,
	transactionInteractor interactor.TransactionInteractor,
	nodeAddresses map[string]struct{},
	built []filter.Filter,
) error {
	addresses := maps.Clone(nodeAddresses)
	for _, f := range built {
		for _, address := range f.Addresses() {
			addresses[address] = struct{}{}
		}
	}
	if len(addresses) == len(nodeAddresses) {
		return nil
	}
	return transactionInteractor.UpdateTransactionsAddresses(ctx, slices.Sorted(maps.Keys(addresses)))
}

var _ PermanentTrigger = (*DynamicFilterPermanentTrigger[event.SolanaContractEvent])(nil)
