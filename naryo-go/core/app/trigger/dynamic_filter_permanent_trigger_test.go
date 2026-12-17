//go:build test

package trigger

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/configurationmanager"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/db"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/interactor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/block"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter/solana"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/store"
)

const (
	dynamicMintAddress  = "So11111111111111111111111111111111111111112"
	tokenProgramAddress = "TokenkegQfeZyiNwAJbNbGKPFXCWuBvf9Ss623VQ5DA"
)

// fakeFilterStore is a hand-written test double for store.FilterStore that
// records every saved filter and every SaveAll call, failing with err when
// set (in which case nothing is recorded as saved, as SaveAll is atomic).
type fakeFilterStore struct {
	saved        []filter.Filter
	saveAllCalls int
	err          error
}

func (s *fakeFilterStore) Save(ctx context.Context, data filter.Filter) error {
	return s.SaveAll(ctx, []filter.Filter{data})
}

func (s *fakeFilterStore) SaveAll(_ context.Context, data []filter.Filter) error {
	s.saveAllCalls++
	if s.err != nil {
		return s.err
	}
	s.saved = append(s.saved, data...)
	return nil
}

func (s *fakeFilterStore) Supports(store.Type, reflect.Type) bool { return false }

type stubFilterConfigurationManager struct {
	filters []filter.Filter
	err     error
}

func (s *stubFilterConfigurationManager) Load(context.Context) ([]filter.Filter, error) {
	return s.filters, s.err
}

func intPtr(i int) *int { return &i }

// mustDynamicFilters returns an EVENT template restricted to the mint at
// position 0 and a TRANSACTION template over the address at position 0.
func mustDynamicFilters(t *testing.T) []filter.DynamicFilter {
	t.Helper()
	spec, err := solana.NewDynamicSplNativeSpecification(solana.SplInstructionMintTo, intPtr(0))
	tokenProgram := tokenProgramAddress
	require.NoError(t, err)
	eventTemplate, err := filter.NewDynamicEventFilter("mints", filter.ScopeContract, &tokenProgram, nil, spec)
	require.NoError(t, err)
	transactionTemplate, err := filter.NewDynamicTransactionFilter(
		"failed-mints", filter.IdentifierTypeAddresses, []int{0}, []filter.TransactionStatus{filter.TransactionStatusFailed},
	)
	require.NoError(t, err)
	return []filter.DynamicFilter{eventTemplate, transactionTemplate}
}

func mustParentFilter(t *testing.T, nodeID uuid.UUID, dynamicFilters []filter.DynamicFilter) *filter.EventFilter {
	t.Helper()
	spec, err := solana.NewSplNativeSpecification(solana.SplInstructionInitializeMint, nil)
	tokenProgram := tokenProgramAddress
	require.NoError(t, err)
	f, err := filter.NewEventFilter(uuid.New(), "factory", nodeID, filter.ScopeContract, &tokenProgram, spec, nil, dynamicFilters)
	require.NoError(t, err)
	return f
}

func mustFactoryEvent(t *testing.T, nodeID, filterID uuid.UUID) event.SolanaContractEvent {
	t.Helper()
	mint, err := parameter.NewSolanaPublicKeyParameter(0, dynamicMintAddress)
	require.NoError(t, err)
	e, err := event.NewSolanaContractEvent(
		nodeID, filterID, "programID", "signature", 1, 0,
		[]parameter.ContractEventParameter{mint}, "initializeMint", common.CommitmentConfirmed,
	)
	require.NoError(t, err)
	return e
}

// fakeTransactionInteractor is a hand-written test double for
// interactor.TransactionInteractor that records the addresses of every
// UpdateTransactionsAddresses call, failing with err when set.
type fakeTransactionInteractor struct {
	updates [][]string
	err     error
}

func (f *fakeTransactionInteractor) Type() interactor.Type { return interactor.TypeTransaction }

func (f *fakeTransactionInteractor) Subscribe(context.Context, []string, *uint64) (<-chan block.SolanaSubscriptionUpdate, <-chan error, error) {
	return nil, nil, nil
}

func (f *fakeTransactionInteractor) UpdateTransactionsAddresses(_ context.Context, addresses []string) error {
	f.updates = append(f.updates, addresses)
	return f.err
}

func (f *fakeTransactionInteractor) GetFirstAvailableSlot(context.Context) (*uint64, error) {
	return nil, nil
}

func (f *fakeTransactionInteractor) Stop() error { return nil }

func (f *fakeTransactionInteractor) Close() {}

// stubInteractor is an interactor.Interactor that only reports its type.
type stubInteractor struct {
	interactorType interactor.Type
}

func (s stubInteractor) Type() interactor.Type { return s.interactorType }

// fakeCache is a hand-written test double for cache.Cache that records the
// key of every Delete call, failing with deleteErr when set.
type fakeCache struct {
	deleted   []string
	deleteErr error
}

func (c *fakeCache) Get(context.Context, string) (any, error) {
	return nil, errors.New("key not found")
}

func (c *fakeCache) Set(context.Context, string, any) error { return nil }

func (c *fakeCache) Delete(_ context.Context, key string) error {
	c.deleted = append(c.deleted, key)
	return c.deleteErr
}

// fakeTransaction is a hand-written test double for db.Transaction: a
// successful Commit runs the AfterCommit callbacks, Rollback discards them.
type fakeTransaction struct {
	afterCommit []func()
}

func (t *fakeTransaction) Commit() error {
	for _, fn := range t.afterCommit {
		fn()
	}
	t.afterCommit = nil
	return nil
}

func (t *fakeTransaction) Rollback() error {
	t.afterCommit = nil
	return nil
}

func (t *fakeTransaction) AfterCommit(fn func()) { t.afterCommit = append(t.afterCommit, fn) }

type fakeTxCtxKey struct{}

// fakeTransactionManager is a hand-written test double for
// db.TransactionManager that reads the transaction a test put in the context
// with withFakeTransaction.
type fakeTransactionManager struct{}

func (fakeTransactionManager) WithTransactionValue(parent context.Context) (context.Context, error) {
	return parent, nil
}

func (fakeTransactionManager) WithNewTransactionValue(parent context.Context) (context.Context, error) {
	return parent, nil
}

func (fakeTransactionManager) TransactionValue(ctx context.Context) db.Transaction {
	if tx, ok := ctx.Value(fakeTxCtxKey{}).(*fakeTransaction); ok {
		return tx
	}
	return nil
}

func (m fakeTransactionManager) HasTransactionValue(ctx context.Context) bool {
	return m.TransactionValue(ctx) != nil
}

func withFakeTransaction(ctx context.Context, tx *fakeTransaction) context.Context {
	return context.WithValue(ctx, fakeTxCtxKey{}, tx)
}

func newDynamicFilterTrigger(filterStore *fakeFilterStore, manager *stubFilterConfigurationManager) *DynamicFilterPermanentTrigger[event.SolanaContractEvent] {
	return newDynamicFilterTriggerWithInteractor(filterStore, manager, stubInteractor{interactorType: interactor.TypeBlock})
}

func newDynamicFilterTriggerWithInteractor(
	filterStore *fakeFilterStore,
	manager *stubFilterConfigurationManager,
	nodeInteractor interactor.Interactor,
) *DynamicFilterPermanentTrigger[event.SolanaContractEvent] {
	return newDynamicFilterTriggerWithCache(filterStore, manager, nodeInteractor, &fakeCache{})
}

func newDynamicFilterTriggerWithCache(
	filterStore *fakeFilterStore,
	manager *stubFilterConfigurationManager,
	nodeInteractor interactor.Interactor,
	filterCache *fakeCache,
) *DynamicFilterPermanentTrigger[event.SolanaContractEvent] {
	return NewDynamicFilterPermanentTrigger[event.SolanaContractEvent](filterStore, manager, nodeInteractor, filterCache, fakeTransactionManager{})
}

func TestDynamicFilterPermanentTrigger_Supports(t *testing.T) {
	trigger := newDynamicFilterTrigger(&fakeFilterStore{}, &stubFilterConfigurationManager{})

	assert.True(t, trigger.Supports(mustSolanaContractEvent(t)))
	assert.False(t, trigger.Supports(mustSolanaBlockEvent(t)))
	assert.False(t, trigger.Supports(mustSolanaTransactionEvent(t)))
}

func TestDynamicFilterPermanentTrigger_Process_BuildsFilterWithLiteralContractAddress(t *testing.T) {
	const mintProgram = "BgVv7zYbf3L4ECwaeNoNqD6unKWvQtgTwRJ2Dma7iSHQ"
	nodeID := uuid.New()
	issuedSpec, err := solana.NewDynamicAnchorSpecification(solana.AnchorSourceEmitCPI, intPtr(0), nil, "Issued", nil)
	require.NoError(t, err)
	program := mintProgram
	template, err := filter.NewDynamicEventFilter("issued", filter.ScopeContract, &program, nil, issuedSpec)
	require.NoError(t, err)
	parent := mustParentFilter(t, nodeID, []filter.DynamicFilter{template})
	filterStore := &fakeFilterStore{}
	trigger := newDynamicFilterTrigger(filterStore, &stubFilterConfigurationManager{filters: []filter.Filter{parent}})

	err = trigger.Process(context.Background(), mustFactoryEvent(t, nodeID, parent.ID()))

	require.NoError(t, err)
	require.Len(t, filterStore.saved, 1)
	built, ok := filterStore.saved[0].(*filter.EventFilter)
	require.True(t, ok)
	assert.Equal(t, filter.ScopeContract, built.Scope)
	require.NotNil(t, built.ContractAddress)
	assert.Equal(t, mintProgram, *built.ContractAddress, "the contract address is the literal, not read from the event")
	issued, ok := built.Specification.(solana.AnchorSpecification)
	require.True(t, ok)
	require.NotNil(t, issued.AccountAddress)
	assert.Equal(t, dynamicMintAddress, *issued.AccountAddress, "the mint comes from the event's parameter 0")
	assert.Equal(t, "Issued", issued.EventName())
}

func TestDynamicFilterPermanentTrigger_Process_SavesOneFilterPerTemplate(t *testing.T) {
	nodeID := uuid.New()
	parent := mustParentFilter(t, nodeID, mustDynamicFilters(t))
	filterStore := &fakeFilterStore{}
	trigger := newDynamicFilterTrigger(filterStore, &stubFilterConfigurationManager{filters: []filter.Filter{parent}})
	e := mustFactoryEvent(t, nodeID, parent.ID())

	err := trigger.Process(context.Background(), e)

	require.NoError(t, err)
	assert.Equal(t, 1, filterStore.saveAllCalls, "all built filters are saved in a single call")
	require.Len(t, filterStore.saved, 2)

	eventFilter, ok := filterStore.saved[0].(*filter.EventFilter)
	require.True(t, ok)
	assert.Equal(t, nodeID, eventFilter.NodeID())
	assert.Equal(t, filter.Name("mints"), eventFilter.Name())
	splSpec, ok := eventFilter.Specification.(solana.SplNativeSpecification)
	require.True(t, ok)
	require.NotNil(t, splSpec.MintAddress)
	assert.Equal(t, dynamicMintAddress, *splSpec.MintAddress)

	transactionFilter, ok := filterStore.saved[1].(*filter.TransactionFilter)
	require.True(t, ok)
	assert.Equal(t, nodeID, transactionFilter.NodeID())
	assert.Equal(t, []string{dynamicMintAddress}, transactionFilter.Value)

	expected, err := parent.DynamicFilters()[0].MapToFilter(parent.ID(), nodeID, e.Parameters())
	require.NoError(t, err)
	assert.Equal(t, expected.ID(), eventFilter.ID())
}

func TestDynamicFilterPermanentTrigger_Process_SameEventTwiceBuildsSameIDs(t *testing.T) {
	nodeID := uuid.New()
	parent := mustParentFilter(t, nodeID, mustDynamicFilters(t))
	filterStore := &fakeFilterStore{}
	trigger := newDynamicFilterTrigger(filterStore, &stubFilterConfigurationManager{filters: []filter.Filter{parent}})
	e := mustFactoryEvent(t, nodeID, parent.ID())

	require.NoError(t, trigger.Process(context.Background(), e))
	require.NoError(t, trigger.Process(context.Background(), e))

	require.Len(t, filterStore.saved, 4)
	assert.Equal(t, filterStore.saved[0].ID(), filterStore.saved[2].ID())
	assert.Equal(t, filterStore.saved[1].ID(), filterStore.saved[3].ID())
}

func TestDynamicFilterPermanentTrigger_Process_NothingToSave(t *testing.T) {
	nodeID := uuid.New()
	parent := mustParentFilter(t, nodeID, mustDynamicFilters(t))
	withoutTemplates := mustParentFilter(t, nodeID, nil)
	otherNodeParent := mustParentFilter(t, uuid.New(), mustDynamicFilters(t))

	tests := []struct {
		name    string
		filters []filter.Filter
		e       event.Event
	}{
		{
			name:    "ParentNotFound",
			filters: []filter.Filter{parent},
			e:       mustFactoryEvent(t, nodeID, uuid.New()),
		},
		{
			name:    "ParentOfAnotherNode",
			filters: []filter.Filter{otherNodeParent},
			e:       mustFactoryEvent(t, nodeID, otherNodeParent.ID()),
		},
		{
			name:    "ParentWithoutDynamicFilters",
			filters: []filter.Filter{withoutTemplates},
			e:       mustFactoryEvent(t, nodeID, withoutTemplates.ID()),
		},
		{
			name:    "NotAContractEvent",
			filters: []filter.Filter{parent},
			e:       mustSolanaBlockEvent(t),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			filterStore := &fakeFilterStore{}
			txInteractor := &fakeTransactionInteractor{}
			trigger := newDynamicFilterTriggerWithInteractor(filterStore, &stubFilterConfigurationManager{filters: tt.filters}, txInteractor)

			err := trigger.Process(context.Background(), tt.e)

			require.NoError(t, err)
			assert.Empty(t, filterStore.saved)
			assert.Empty(t, txInteractor.updates)
		})
	}
}

func TestDynamicFilterPermanentTrigger_Process_LoadError(t *testing.T) {
	loadErr := errors.New("load failed")
	filterStore := &fakeFilterStore{}
	trigger := newDynamicFilterTrigger(filterStore, &stubFilterConfigurationManager{err: loadErr})

	err := trigger.Process(context.Background(), mustFactoryEvent(t, uuid.New(), uuid.New()))

	assert.ErrorIs(t, err, loadErr)
	assert.Empty(t, filterStore.saved)
}

// The filters of one event are saved all or nothing: a template that fails
// to build means none is saved, not even the ones that built fine.
func TestDynamicFilterPermanentTrigger_Process_FailingTemplateSavesNothing(t *testing.T) {
	nodeID := uuid.New()
	unresolvable, err := filter.NewDynamicTransactionFilter(
		"unresolvable", filter.IdentifierTypeAddresses, []int{9}, nil,
	)
	require.NoError(t, err)
	templates := append(mustDynamicFilters(t), unresolvable)
	parent := mustParentFilter(t, nodeID, templates)
	filterStore := &fakeFilterStore{}
	trigger := newDynamicFilterTrigger(filterStore, &stubFilterConfigurationManager{filters: []filter.Filter{parent}})

	err = trigger.Process(context.Background(), mustFactoryEvent(t, nodeID, parent.ID()))

	assert.ErrorIs(t, err, domainerrors.ErrValidation)
	assert.ErrorContains(t, err, "unresolvable")
	assert.Zero(t, filterStore.saveAllCalls)
	assert.Empty(t, filterStore.saved)
}

func TestDynamicFilterPermanentTrigger_Process_SaveError(t *testing.T) {
	nodeID := uuid.New()
	parent := mustParentFilter(t, nodeID, mustDynamicFilters(t))
	saveErr := errors.New("save failed")
	trigger := newDynamicFilterTrigger(&fakeFilterStore{err: saveErr}, &stubFilterConfigurationManager{filters: []filter.Filter{parent}})

	err := trigger.Process(context.Background(), mustFactoryEvent(t, nodeID, parent.ID()))

	assert.ErrorIs(t, err, saveErr)
	assert.ErrorContains(t, err, "failed to save dynamic filters")
}

func TestDynamicFilterPermanentTrigger_Process_UpdatesSubscriptionWithAllNodeAddresses(t *testing.T) {
	nodeID := uuid.New()
	parent := mustParentFilter(t, nodeID, mustDynamicFilters(t))
	nodeFilter := mustTransactionFilter(t, nodeID, "B111111111111111111111111111111111111111111")
	otherNodeFilter := mustTransactionFilter(t, uuid.New(), "C111111111111111111111111111111111111111111")
	txInteractor := &fakeTransactionInteractor{}
	trigger := newDynamicFilterTriggerWithInteractor(
		&fakeFilterStore{},
		&stubFilterConfigurationManager{filters: []filter.Filter{parent, nodeFilter, otherNodeFilter}},
		txInteractor,
	)

	err := trigger.Process(context.Background(), mustFactoryEvent(t, nodeID, parent.ID()))

	require.NoError(t, err)
	require.Len(t, txInteractor.updates, 1)
	assert.Equal(t, []string{"B111111111111111111111111111111111111111111", dynamicMintAddress, tokenProgramAddress}, txInteractor.updates[0])
}

// Reprocessing an event builds filters whose addresses are already watched,
// so the subscription is left as it is.
func TestDynamicFilterPermanentTrigger_Process_NoNewAddressSkipsUpdate(t *testing.T) {
	nodeID := uuid.New()
	parent := mustParentFilter(t, nodeID, mustDynamicFilters(t))
	alreadyWatched := mustTransactionFilter(t, nodeID, dynamicMintAddress)
	filterStore := &fakeFilterStore{}
	txInteractor := &fakeTransactionInteractor{}
	trigger := newDynamicFilterTriggerWithInteractor(
		filterStore,
		&stubFilterConfigurationManager{filters: []filter.Filter{parent, alreadyWatched}},
		txInteractor,
	)

	err := trigger.Process(context.Background(), mustFactoryEvent(t, nodeID, parent.ID()))

	require.NoError(t, err)
	assert.Len(t, filterStore.saved, 2)
	assert.Empty(t, txInteractor.updates)
}

func TestDynamicFilterPermanentTrigger_Process_BlockInteractorSavesWithoutUpdate(t *testing.T) {
	nodeID := uuid.New()
	parent := mustParentFilter(t, nodeID, mustDynamicFilters(t))
	filterStore := &fakeFilterStore{}
	trigger := newDynamicFilterTriggerWithInteractor(
		filterStore,
		&stubFilterConfigurationManager{filters: []filter.Filter{parent}},
		stubInteractor{interactorType: interactor.TypeBlock},
	)

	err := trigger.Process(context.Background(), mustFactoryEvent(t, nodeID, parent.ID()))

	require.NoError(t, err)
	assert.Len(t, filterStore.saved, 2)
}

func TestDynamicFilterPermanentTrigger_Process_NoUpdateWhenNothingSaved(t *testing.T) {
	nodeID := uuid.New()
	parent := mustParentFilter(t, nodeID, mustDynamicFilters(t))
	unresolvable, err := filter.NewDynamicTransactionFilter(
		"unresolvable", filter.IdentifierTypeAddresses, []int{9}, nil,
	)
	require.NoError(t, err)
	failingParent := mustParentFilter(t, nodeID, append(mustDynamicFilters(t), unresolvable))

	tests := []struct {
		name        string
		filterStore *fakeFilterStore
		parent      *filter.EventFilter
	}{
		{name: "SaveError", filterStore: &fakeFilterStore{err: errors.New("save failed")}, parent: parent},
		{name: "FailingTemplate", filterStore: &fakeFilterStore{}, parent: failingParent},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			txInteractor := &fakeTransactionInteractor{}
			trigger := newDynamicFilterTriggerWithInteractor(
				tt.filterStore,
				&stubFilterConfigurationManager{filters: []filter.Filter{tt.parent}},
				txInteractor,
			)

			err := trigger.Process(context.Background(), mustFactoryEvent(t, nodeID, tt.parent.ID()))

			require.Error(t, err)
			assert.Empty(t, txInteractor.updates)
		})
	}
}

// An update that fails is returned, but the filters stay saved for the next
// subscription to pick up.
func TestDynamicFilterPermanentTrigger_Process_UpdateError(t *testing.T) {
	nodeID := uuid.New()
	parent := mustParentFilter(t, nodeID, mustDynamicFilters(t))
	updateErr := errors.New("stream write failed")
	filterStore := &fakeFilterStore{}
	trigger := newDynamicFilterTriggerWithInteractor(
		filterStore,
		&stubFilterConfigurationManager{filters: []filter.Filter{parent}},
		&fakeTransactionInteractor{err: updateErr},
	)

	err := trigger.Process(context.Background(), mustFactoryEvent(t, nodeID, parent.ID()))

	assert.ErrorIs(t, err, updateErr)
	assert.ErrorContains(t, err, "failed to update subscription addresses")
	assert.Len(t, filterStore.saved, 2)
}

// Without an active subscription (e.g. while the subscriber backfills before
// subscribing) there is nothing to update: the next subscription loads the
// saved filters.
func TestDynamicFilterPermanentTrigger_Process_NoActiveSubscription_IsNotAnError(t *testing.T) {
	nodeID := uuid.New()
	parent := mustParentFilter(t, nodeID, mustDynamicFilters(t))
	filterStore := &fakeFilterStore{}
	trigger := newDynamicFilterTriggerWithInteractor(
		filterStore,
		&stubFilterConfigurationManager{filters: []filter.Filter{parent}},
		&fakeTransactionInteractor{err: fmt.Errorf("helius: %w", interactor.ErrNoActiveSubscription)},
	)

	err := trigger.Process(context.Background(), mustFactoryEvent(t, nodeID, parent.ID()))

	assert.NoError(t, err)
	assert.Len(t, filterStore.saved, 2)
}

func TestDynamicFilterPermanentTrigger_Process_TransactionTypeWithoutTransactionInteractor(t *testing.T) {
	nodeID := uuid.New()
	parent := mustParentFilter(t, nodeID, mustDynamicFilters(t))
	trigger := newDynamicFilterTriggerWithInteractor(
		&fakeFilterStore{},
		&stubFilterConfigurationManager{filters: []filter.Filter{parent}},
		stubInteractor{interactorType: interactor.TypeTransaction},
	)

	err := trigger.Process(context.Background(), mustFactoryEvent(t, nodeID, parent.ID()))

	assert.ErrorContains(t, err, "is not a transaction interactor")
}

func mustTransactionFilter(t *testing.T, nodeID uuid.UUID, address string) *filter.TransactionFilter {
	t.Helper()
	f, err := filter.NewTransactionFilter(uuid.New(), "watched", nodeID, filter.IdentifierTypeAddresses, []string{address}, nil)
	require.NoError(t, err)
	return f
}

func TestDynamicFilterPermanentTrigger_Process_UnsupportedInteractorType(t *testing.T) {
	nodeID := uuid.New()
	parent := mustParentFilter(t, nodeID, mustDynamicFilters(t))
	trigger := newDynamicFilterTriggerWithInteractor(
		&fakeFilterStore{},
		&stubFilterConfigurationManager{filters: []filter.Filter{parent}},
		stubInteractor{interactorType: interactor.Type("OTHER")},
	)

	err := trigger.Process(context.Background(), mustFactoryEvent(t, nodeID, parent.ID()))

	assert.ErrorContains(t, err, "unsupported interactor type: OTHER")
}

func TestDynamicFilterPermanentTrigger_Process_EvictsFiltersCacheAfterSave(t *testing.T) {
	nodeID := uuid.New()
	parent := mustParentFilter(t, nodeID, mustDynamicFilters(t))
	filterCache := &fakeCache{}
	trigger := newDynamicFilterTriggerWithCache(
		&fakeFilterStore{},
		&stubFilterConfigurationManager{filters: []filter.Filter{parent}},
		stubInteractor{interactorType: interactor.TypeBlock},
		filterCache,
	)

	err := trigger.Process(context.Background(), mustFactoryEvent(t, nodeID, parent.ID()))

	require.NoError(t, err)
	assert.Equal(t, []string{configurationmanager.CacheKey}, filterCache.deleted)
}

// A failing eviction is returned before the subscription is updated, as the
// stale cache would keep serving the filters without the new ones.
func TestDynamicFilterPermanentTrigger_Process_EvictError_ReturnsError(t *testing.T) {
	nodeID := uuid.New()
	parent := mustParentFilter(t, nodeID, mustDynamicFilters(t))
	filterStore := &fakeFilterStore{}
	txInteractor := &fakeTransactionInteractor{}
	evictErr := errors.New("cache unavailable")
	trigger := newDynamicFilterTriggerWithCache(
		filterStore,
		&stubFilterConfigurationManager{filters: []filter.Filter{parent}},
		txInteractor,
		&fakeCache{deleteErr: evictErr},
	)

	err := trigger.Process(context.Background(), mustFactoryEvent(t, nodeID, parent.ID()))

	require.ErrorIs(t, err, evictErr)
	assert.Len(t, filterStore.saved, 2)
	assert.Empty(t, txInteractor.updates)
}

// With a transaction in the context, the saved filters are only visible once
// it commits: evicting earlier would let a reload outside the transaction
// cache the list without them. The eviction waits for the commit.
func TestDynamicFilterPermanentTrigger_Process_WithTransaction_EvictsOnlyAfterCommit(t *testing.T) {
	nodeID := uuid.New()
	parent := mustParentFilter(t, nodeID, mustDynamicFilters(t))
	filterCache := &fakeCache{}
	tx := &fakeTransaction{}
	trigger := newDynamicFilterTriggerWithCache(
		&fakeFilterStore{},
		&stubFilterConfigurationManager{filters: []filter.Filter{parent}},
		stubInteractor{interactorType: interactor.TypeBlock},
		filterCache,
	)

	err := trigger.Process(withFakeTransaction(context.Background(), tx), mustFactoryEvent(t, nodeID, parent.ID()))

	require.NoError(t, err)
	assert.Empty(t, filterCache.deleted, "the cache must not be evicted before the commit")
	require.NoError(t, tx.Commit())
	assert.Equal(t, []string{configurationmanager.CacheKey}, filterCache.deleted)
}

func TestDynamicFilterPermanentTrigger_Process_WithTransaction_RollbackDoesNotEvict(t *testing.T) {
	nodeID := uuid.New()
	parent := mustParentFilter(t, nodeID, mustDynamicFilters(t))
	filterCache := &fakeCache{}
	tx := &fakeTransaction{}
	trigger := newDynamicFilterTriggerWithCache(
		&fakeFilterStore{},
		&stubFilterConfigurationManager{filters: []filter.Filter{parent}},
		stubInteractor{interactorType: interactor.TypeBlock},
		filterCache,
	)

	err := trigger.Process(withFakeTransaction(context.Background(), tx), mustFactoryEvent(t, nodeID, parent.ID()))

	require.NoError(t, err)
	require.NoError(t, tx.Rollback())
	require.NoError(t, tx.Commit())
	assert.Empty(t, filterCache.deleted)
}

// Once the transaction has committed, a failing eviction can't undo it: it is
// logged, and Process, which already returned, has updated the subscription.
func TestDynamicFilterPermanentTrigger_Process_WithTransaction_EvictErrorIsNotReturned(t *testing.T) {
	nodeID := uuid.New()
	parent := mustParentFilter(t, nodeID, mustDynamicFilters(t))
	txInteractor := &fakeTransactionInteractor{}
	filterCache := &fakeCache{deleteErr: errors.New("cache unavailable")}
	tx := &fakeTransaction{}
	trigger := newDynamicFilterTriggerWithCache(
		&fakeFilterStore{},
		&stubFilterConfigurationManager{filters: []filter.Filter{parent}},
		txInteractor,
		filterCache,
	)

	err := trigger.Process(withFakeTransaction(context.Background(), tx), mustFactoryEvent(t, nodeID, parent.ID()))

	require.NoError(t, err)
	assert.Len(t, txInteractor.updates, 1)
	require.NoError(t, tx.Commit())
	assert.Equal(t, []string{configurationmanager.CacheKey}, filterCache.deleted)
}

func TestDynamicFilterPermanentTrigger_Process_NoEvictionWhenNothingSaved(t *testing.T) {
	nodeID := uuid.New()
	parent := mustParentFilter(t, nodeID, mustDynamicFilters(t))
	withoutTemplates := mustParentFilter(t, nodeID, nil)
	unresolvable, err := filter.NewDynamicTransactionFilter(
		"unresolvable", filter.IdentifierTypeAddresses, []int{9}, nil,
	)
	require.NoError(t, err)
	failingParent := mustParentFilter(t, nodeID, append(mustDynamicFilters(t), unresolvable))

	tests := []struct {
		name        string
		filterStore *fakeFilterStore
		parent      *filter.EventFilter
	}{
		{name: "ParentWithoutDynamicFilters", filterStore: &fakeFilterStore{}, parent: withoutTemplates},
		{name: "SaveError", filterStore: &fakeFilterStore{err: errors.New("save failed")}, parent: parent},
		{name: "FailingTemplate", filterStore: &fakeFilterStore{}, parent: failingParent},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			filterCache := &fakeCache{}
			trigger := newDynamicFilterTriggerWithCache(
				tt.filterStore,
				&stubFilterConfigurationManager{filters: []filter.Filter{tt.parent}},
				stubInteractor{interactorType: interactor.TypeBlock},
				filterCache,
			)

			_ = trigger.Process(context.Background(), mustFactoryEvent(t, nodeID, tt.parent.ID()))

			assert.Empty(t, filterCache.deleted)
		})
	}
}
