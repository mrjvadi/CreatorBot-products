// Package cache is the two-layer media cache.
//
// Layer 1 (global): resolved media metadata keyed by source:shortcode with
// a short TTL and an LRU size cap. A hit here means no resolver call, so
// no account/proxy quota is burned — this is where the ~50% duplicate
// traffic of a viral reel is absorbed.
//
// Layer 2 (per instance): Telegram file_id keyed by
// instance_id+source:shortcode. file_id is bot-specific, so it must never
// be shared across instances; a hit here also skips the upload bandwidth.
package cache

import (
	"container/list"
	"sync"
	"time"

	"github.com/mrjvadi/products/downloader/internal/domain"
)

// MediaCache is layer 1.
type MediaCache struct {
	mu      sync.Mutex
	ttl     time.Duration
	max     int
	now     func() time.Time
	ll      *list.List // front = most recent
	entries map[string]*list.Element
}

type entry struct {
	key string
	m   domain.Media
	exp time.Time
}

// NewMediaCache builds layer 1. ttl<=0 or max<=0 fall back to safe caps.
func NewMediaCache(ttl time.Duration, max int) *MediaCache {
	if ttl <= 0 {
		ttl = 48 * time.Hour
	}
	if max <= 0 {
		max = 20000
	}
	return &MediaCache{ttl: ttl, max: max, now: time.Now,
		ll: list.New(), entries: map[string]*list.Element{}}
}

// Get returns fresh media for key.
func (c *MediaCache) Get(key string) (domain.Media, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.entries[key]
	if !ok {
		return domain.Media{}, false
	}
	e := el.Value.(*entry)
	if c.now().After(e.exp) {
		c.remove(el)
		return domain.Media{}, false
	}
	c.ll.MoveToFront(el)
	return e.m, true
}

// Put stores media, evicting least-recently-used entries over the cap.
func (c *MediaCache) Put(m domain.Media) {
	c.mu.Lock()
	defer c.mu.Unlock()
	key := m.Key()
	if el, ok := c.entries[key]; ok {
		e := el.Value.(*entry)
		e.m, e.exp = m, c.now().Add(c.ttl)
		c.ll.MoveToFront(el)
		return
	}
	el := c.ll.PushFront(&entry{key: key, m: m, exp: c.now().Add(c.ttl)})
	c.entries[key] = el
	for c.ll.Len() > c.max {
		c.remove(c.ll.Back())
	}
}

// Purge removes one key (takedown).
func (c *MediaCache) Purge(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.entries[key]; ok {
		c.remove(el)
	}
}

// Len is the current entry count (panel/stats).
func (c *MediaCache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ll.Len()
}

func (c *MediaCache) remove(el *list.Element) {
	if el == nil {
		return
	}
	delete(c.entries, el.Value.(*entry).key)
	c.ll.Remove(el)
}

// FileIDCache is layer 2, strictly per instance.
type FileIDCache struct {
	mu sync.Mutex
	m  map[string]string // instance\x00key -> file_id
}

// NewFileIDCache builds layer 2.
func NewFileIDCache() *FileIDCache { return &FileIDCache{m: map[string]string{}} }

func fkey(instanceID, key string) string { return instanceID + "\x00" + key }

// Get returns the file_id for this instance only.
func (c *FileIDCache) Get(instanceID, key string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.m[fkey(instanceID, key)]
	return v, ok
}

// Put stores a file_id under this instance only.
func (c *FileIDCache) Put(instanceID, key, fileID string) {
	if instanceID == "" || fileID == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m[fkey(instanceID, key)] = fileID
}

// PurgeKey removes a media key from every instance (global takedown).
func (c *FileIDCache) PurgeKey(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k := range c.m {
		if len(k) > len(key) && k[len(k)-len(key):] == key {
			delete(c.m, k)
		}
	}
}
