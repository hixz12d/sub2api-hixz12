package securityaudit

import (
	"container/list"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"sync"
	"time"
)

const (
	// DefaultPassCacheTTL is how long a final allow verdict is reused for the
	// exact same scan text (Claude Code resends the same user turn on every
	// tool continuation).
	DefaultPassCacheTTL = 30 * time.Minute
	// DefaultPassCacheMaxEntries bounds the in-process pass cache.
	DefaultPassCacheMaxEntries = 50000
)

// The allow and upstream-refusal caches use separate instances and key spaces.
// A hit never extends the original deadline.
type promptPassCache struct {
	mu         sync.Mutex
	ttl        time.Duration
	maxEntries int
	order      *list.List // front = oldest insertion
	entries    map[string]*list.Element
}

type passCacheEntry struct {
	key       string
	expiresAt time.Time
}

func newPromptPassCache(ttl time.Duration, maxEntries int) *promptPassCache {
	if ttl <= 0 {
		ttl = DefaultPassCacheTTL
	}
	if maxEntries < 1 {
		maxEntries = DefaultPassCacheMaxEntries
	}
	return &promptPassCache{ttl: ttl, maxEntries: maxEntries, order: list.New(), entries: map[string]*list.Element{}}
}

// passCacheKey binds a verdict to the config version, the enabled endpoint set
// and models, and the exact scan text.
func passCacheKey(cfg ActiveConfig, endpoints []ActiveEndpoint, scanText string) string {
	hasher := sha256.New()
	_, _ = hasher.Write([]byte(strconv.FormatInt(cfg.ConfigVersion, 10)))
	_, _ = hasher.Write([]byte{0})
	for _, endpoint := range endpoints {
		_, _ = hasher.Write([]byte(endpoint.ID))
		_, _ = hasher.Write([]byte{0})
		_, _ = hasher.Write([]byte(endpoint.Model))
		_, _ = hasher.Write([]byte{0})
	}
	_, _ = hasher.Write([]byte{1})
	_, _ = hasher.Write([]byte(scanText))
	return hex.EncodeToString(hasher.Sum(nil))
}

// Hit reports whether key holds an unexpired verdict.
func (c *promptPassCache) Hit(key string, now time.Time) bool {
	return c.remaining(key, now) > 0
}

func (c *promptPassCache) remaining(key string, now time.Time) time.Duration {
	if c == nil || key == "" {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	element, ok := c.entries[key]
	if !ok {
		return 0
	}
	entry := element.Value.(*passCacheEntry)
	if !now.Before(entry.expiresAt) {
		c.order.Remove(element)
		delete(c.entries, key)
		return 0
	}
	return entry.expiresAt.Sub(now)
}

// Delete drops key, e.g. when the upstream refused a request the cached
// verdict had allowed.
func (c *promptPassCache) Delete(key string) {
	if c == nil || key == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if element, ok := c.entries[key]; ok {
		c.order.Remove(element)
		delete(c.entries, key)
	}
}

// Store records a verdict for key, evicting the oldest entries when the
// cache is full.
func (c *promptPassCache) Store(key string, now time.Time) {
	if c != nil {
		c.storeUntil(key, now.Add(c.ttl))
	}
}

func (c *promptPassCache) storeUntil(key string, expiresAt time.Time) {
	if c == nil || key == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if element, ok := c.entries[key]; ok {
		entry := element.Value.(*passCacheEntry)
		// Concurrent refusals must not shorten an explicit policy cooldown.
		if entry.expiresAt.After(expiresAt) {
			return
		}
		entry.expiresAt = expiresAt
		c.order.MoveToBack(element)
		return
	}
	for len(c.entries) >= c.maxEntries {
		oldest := c.order.Front()
		if oldest == nil {
			break
		}
		c.order.Remove(oldest)
		delete(c.entries, oldest.Value.(*passCacheEntry).key)
	}
	c.entries[key] = c.order.PushBack(&passCacheEntry{key: key, expiresAt: expiresAt})
}
