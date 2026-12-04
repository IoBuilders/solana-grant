package cache

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/patrickmn/go-cache"
	cachecore "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/cache"
)

const DefaultCleanupInterval = 60 * time.Minute

type GoCache struct {
	ttls   map[string]time.Duration
	client *cache.Cache
}

func NewGoCache(ttls map[string]time.Duration) *GoCache {
	return &GoCache{
		ttls:   ttls,
		client: cache.New(cache.NoExpiration, DefaultCleanupInterval),
	}
}

func (c *GoCache) Get(ctx context.Context, key string) (any, error) {
	if val, found := c.client.Get(key); found {
		return val, nil
	}
	keyConfigPrefix, _, _ := strings.Cut(key, cachecore.CacheKeySeparator)
	return nil, fmt.Errorf("key %s not found in the cache", keyConfigPrefix)
}

func (c *GoCache) Set(ctx context.Context, key string, value any) error {
	// No expiration if the key is not found in the ttl config
	keyConfigPrefix, _, _ := strings.Cut(key, cachecore.CacheKeySeparator)
	c.client.Set(key, value, c.ttls[keyConfigPrefix])
	return nil
}

func (c *GoCache) Delete(ctx context.Context, key string) error {
	c.client.Delete(key)
	return nil
}

var _ cachecore.Cache = (*GoCache)(nil)
