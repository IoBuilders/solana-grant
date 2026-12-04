//go:build test

package configurationmanager

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/descriptor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/sourceprovider"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
)

// --- stubs ---

type stubCache struct {
	elements map[string]any
	setErr   error
}

func newStubCache() *stubCache {
	return &stubCache{elements: make(map[string]any)}
}

func (c *stubCache) Get(_ context.Context, key string) (any, error) {
	value, ok := c.elements[key]
	if !ok {
		return nil, errors.New("key not found")
	}
	return value, nil
}

func (c *stubCache) Set(_ context.Context, key string, value any) error {
	if c.setErr != nil {
		return c.setErr
	}
	c.elements[key] = value
	return nil
}

func (c *stubCache) Delete(_ context.Context, key string) error {
	delete(c.elements, key)
	return nil
}

// --- tests ---

func TestDefaultFilterConfigurationManagerCache_Load_CacheMiss_LoadsAndStores(t *testing.T) {
	f1 := &stubDomainFilter{id: uuid.New()}
	provider := &stubFilterSourceProvider{
		priority: 1,
		items:    []descriptor.Filter{&stubFilterDescriptor{result: f1}},
	}
	c := newStubCache()
	cm := NewDefaultFilterConfigurationManagerCache([]sourceprovider.FilterSourceProvider{provider}, c)

	result, err := cm.Load(context.Background())

	require.NoError(t, err)
	assert.Equal(t, []filter.Filter{f1}, result)
	assert.Equal(t, []filter.Filter{f1}, c.elements[CacheKey])
}

func TestDefaultFilterConfigurationManagerCache_Load_CacheHit_SkipsProviders(t *testing.T) {
	cached := &stubDomainFilter{id: uuid.New()}
	// The provider fails — if Load delegated to it, the error would surface.
	provider := &stubFilterSourceProvider{priority: 1, err: errors.New("source unavailable")}
	c := newStubCache()
	c.elements[CacheKey] = []filter.Filter{cached}
	cm := NewDefaultFilterConfigurationManagerCache([]sourceprovider.FilterSourceProvider{provider}, c)

	result, err := cm.Load(context.Background())

	require.NoError(t, err)
	assert.Equal(t, []filter.Filter{cached}, result)
}

func TestDefaultFilterConfigurationManagerCache_Load_SecondCall_ReturnsCachedValue(t *testing.T) {
	first := &stubDomainFilter{id: uuid.New()}
	second := &stubDomainFilter{id: uuid.New()}
	provider := &stubFilterSourceProvider{
		priority: 1,
		items:    []descriptor.Filter{&stubFilterDescriptor{result: first}},
	}
	cm := NewDefaultFilterConfigurationManagerCache([]sourceprovider.FilterSourceProvider{provider}, newStubCache())

	_, err := cm.Load(context.Background())
	require.NoError(t, err)

	// Change the source — the cached result must still be returned.
	provider.items = []descriptor.Filter{&stubFilterDescriptor{result: second}}
	result, err := cm.Load(context.Background())

	require.NoError(t, err)
	assert.Equal(t, []filter.Filter{first}, result)
}

func TestDefaultFilterConfigurationManagerCache_Load_ProviderError_NotCached(t *testing.T) {
	providerErr := errors.New("source unavailable")
	provider := &stubFilterSourceProvider{priority: 1, err: providerErr}
	c := newStubCache()
	cm := NewDefaultFilterConfigurationManagerCache([]sourceprovider.FilterSourceProvider{provider}, c)

	_, err := cm.Load(context.Background())

	assert.ErrorIs(t, err, providerErr)
	assert.NotContains(t, c.elements, CacheKey)
}

func TestDefaultFilterConfigurationManagerCache_Load_CacheSetError(t *testing.T) {
	setErr := errors.New("cache unavailable")
	provider := &stubFilterSourceProvider{
		priority: 1,
		items:    []descriptor.Filter{&stubFilterDescriptor{result: &stubDomainFilter{id: uuid.New()}}},
	}
	c := newStubCache()
	c.setErr = setErr
	cm := NewDefaultFilterConfigurationManagerCache([]sourceprovider.FilterSourceProvider{provider}, c)

	result, err := cm.Load(context.Background())

	assert.ErrorIs(t, err, setErr)
	assert.Nil(t, result)
}
