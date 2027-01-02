package app

import (
	"container/list"
	"context"
	"fmt"
	"runtime"
	"sync"
)

const defaultThumbCacheBytes = 32 << 20 // 32 MiB bounded in-memory LRU

type thumbCacheEntry struct {
	key         string
	data        []byte
	contentType string
	etag        string
	size        int64
}

type thumbFlight struct {
	done  chan struct{}
	entry thumbCacheEntry
	err   error
}

// thumbCache is a read-only, strictly bounded in-memory LRU cache for resized
// cover/hero thumbnails with singleflight deduplication and a concurrency cap.
// It never writes files to disk.
type thumbCache struct {
	maxBytes int64
	sem      chan struct{}

	mu       sync.Mutex
	used     int64
	ll       *list.List
	items    map[string]*list.Element
	inflight map[string]*thumbFlight
	hits     uint64
	misses   uint64
}

func newThumbCache(maxBytes int64) *thumbCache {
	if maxBytes <= 0 {
		maxBytes = defaultThumbCacheBytes
	}
	workers := runtime.NumCPU()
	if workers < 2 {
		workers = 2
	}
	if workers > 4 {
		workers = 4
	}
	return &thumbCache{
		maxBytes: maxBytes,
		sem:      make(chan struct{}, workers),
		ll:       list.New(),
		items:    make(map[string]*list.Element),
		inflight: make(map[string]*thumbFlight),
	}
}

func (c *thumbCache) getOrCompute(
	ctx context.Context,
	key string,
	compute func() (data []byte, contentType string, etag string, err error),
) (thumbCacheEntry, error) {
	c.mu.Lock()
	if elem, ok := c.items[key]; ok {
		c.ll.MoveToFront(elem)
		c.hits++
		entry := elem.Value.(thumbCacheEntry)
		c.mu.Unlock()
		return entry, nil
	}
	if fl, ok := c.inflight[key]; ok {
		c.mu.Unlock()
		select {
		case <-fl.done:
			return fl.entry, fl.err
		case <-ctx.Done():
			return thumbCacheEntry{}, ctx.Err()
		}
	}
	if err := ctx.Err(); err != nil {
		c.mu.Unlock()
		return thumbCacheEntry{}, err
	}
	c.misses++
	fl := &thumbFlight{done: make(chan struct{})}
	c.inflight[key] = fl
	c.mu.Unlock()

	// Decouple thumbnail computation from the initiating caller's context so
	// canceling the first request never aborts coalesced waiters for the same key.
	go func() {
		var entry thumbCacheEntry
		var err error
		defer func() {
			if rec := recover(); rec != nil {
				err = fmt.Errorf("thumbnail compute panic: %v", rec)
				entry = thumbCacheEntry{}
			}
			fl.entry = entry
			fl.err = err
			c.mu.Lock()
			delete(c.inflight, key)
			if err == nil && entry.size > 0 && entry.size <= c.maxBytes {
				c.putLocked(entry)
			}
			c.mu.Unlock()
			close(fl.done)
		}()

		c.sem <- struct{}{}
		defer func() { <-c.sem }()

		data, contentType, etag, cerr := compute()
		if cerr != nil {
			err = cerr
			return
		}
		entry = thumbCacheEntry{
			key:         key,
			data:        data,
			contentType: contentType,
			etag:        etag,
			size:        int64(len(data)),
		}
	}()

	select {
	case <-fl.done:
		return fl.entry, fl.err
	case <-ctx.Done():
		return thumbCacheEntry{}, ctx.Err()
	}
}

func (c *thumbCache) putLocked(entry thumbCacheEntry) {
	if elem, ok := c.items[entry.key]; ok {
		prev := elem.Value.(thumbCacheEntry)
		c.used -= prev.size
		elem.Value = entry
		c.used += entry.size
		c.ll.MoveToFront(elem)
	} else {
		elem := c.ll.PushFront(entry)
		c.items[entry.key] = elem
		c.used += entry.size
	}
	for c.used > c.maxBytes && c.ll.Len() > 0 {
		tail := c.ll.Back()
		if tail == nil {
			break
		}
		ev := tail.Value.(thumbCacheEntry)
		c.ll.Remove(tail)
		delete(c.items, ev.key)
		c.used -= ev.size
	}
}

func (c *thumbCache) stats() (entries int, usedBytes int64, hits uint64, misses uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ll.Len(), c.used, c.hits, c.misses
}
