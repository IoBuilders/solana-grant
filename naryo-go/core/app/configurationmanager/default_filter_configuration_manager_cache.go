package configurationmanager

import (
	"context"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/cache"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/sourceprovider"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
)

const CacheKey = "filter-domain"

type DefaultFilterConfigurationManagerCache struct {
	FilterConfigurationManager
	cache cache.Cache
}

func NewDefaultFilterConfigurationManagerCache(providers []sourceprovider.FilterSourceProvider, c cache.Cache) *DefaultFilterConfigurationManagerCache {
	return &DefaultFilterConfigurationManagerCache{
		FilterConfigurationManager: NewDefaultFilterConfigurationManager(providers),
		cache:                      c,
	}
}

func (cm *DefaultFilterConfigurationManagerCache) Load(ctx context.Context) ([]filter.Filter, error) {
	return cache.GetOrSet[[]filter.Filter](ctx, cm.cache, func() ([]filter.Filter, error) {
		return cm.FilterConfigurationManager.Load(ctx)
	}, CacheKey)
}
