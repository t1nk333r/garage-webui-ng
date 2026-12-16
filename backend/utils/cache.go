package utils

import (
	"strings"
	"sync"
	"time"
)

type CacheEntry struct {
	value     interface{}
	expiresAt time.Time
}

type CacheManager struct {
	cache *sync.Map
}

var Cache *CacheManager

func InitCacheManager() {
	Cache = &CacheManager{
		cache: &sync.Map{},
	}
}

func (c *CacheManager) Set(key string, value interface{}, ttl time.Duration) {
	c.cache.Store(key, CacheEntry{
		value:     value,
		expiresAt: time.Now().Add(ttl),
	})
}

func (c *CacheManager) Get(key string) interface{} {
	entry, ok := c.cache.Load(key)
	if !ok {
		return nil
	}

	cacheEntry := entry.(CacheEntry)
	if cacheEntry.expiresAt.Before(time.Now()) {
		c.cache.Delete(key)
		return nil
	}

	return cacheEntry.value
}

func (c *CacheManager) IsExpired(entry CacheEntry) bool {
	return entry.expiresAt.Before(time.Now())
}

// Delete drops the entry stored under exactly key. Use it rather than
// DeletePrefix for a single entry, since "key:c:foo" is a prefix of
// "key:c:foobar".
func (c *CacheManager) Delete(key string) {
	c.cache.Delete(key)
}

// DeletePrefix drops every entry whose key starts with prefix, such as the
// cached bucket keys of a cluster that was edited or removed.
func (c *CacheManager) DeletePrefix(prefix string) {
	c.cache.Range(func(k, _ any) bool {
		if s, ok := k.(string); ok && strings.HasPrefix(s, prefix) {
			c.cache.Delete(k)
		}
		return true
	})
}
