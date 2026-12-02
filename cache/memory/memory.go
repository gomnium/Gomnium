// Package memory implements and registers the "memory" Cache provider.
package memory

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gomnium/gomnium/cache"
)

// Name is the Memory provider's registration name.
const Name = "memory"

// Options configures a new independent Memory instance.
type Options struct {
	// GCInterval is the cleanup interval. Zero means five minutes;
	// a negative value disables the worker (lazy expiration remains active).
	GCInterval time.Duration
}

func init() { cache.MustRegister(Name, New, decodeOptions) }

// New starts an independent provider. Call Close to release items and stop its
// cleanup worker. Values are stored by reference, not serialized or deep copied.
func New(options Options) (cache.Provider, error) {
	interval := options.GCInterval
	if interval == 0 {
		interval = 5 * time.Minute
	}
	m := &memory{items: make(map[cache.Key]cache.Item), stop: make(chan struct{}), done: make(chan struct{})}
	if interval > 0 {
		go m.run(interval)
	} else {
		close(m.done)
	}
	return m, nil
}

func decodeOptions(data map[string]any) (Options, error) {
	var options Options
	for key, value := range data {
		if key != "gc_interval" {
			return Options{}, fmt.Errorf("memory: unknown option %q", key)
		}
		switch value := value.(type) {
		case time.Duration:
			options.GCInterval = value
		case string:
			duration, err := time.ParseDuration(value)
			if err != nil {
				return Options{}, fmt.Errorf("memory: gc_interval must be a duration string")
			}
			options.GCInterval = duration
		default:
			return Options{}, fmt.Errorf("memory: gc_interval must be time.Duration or a duration string")
		}
	}
	return options, nil
}

type memory struct {
	mu     sync.Mutex
	items  map[cache.Key]cache.Item
	stats  cache.Statistics
	closed bool
	stop   chan struct{}
	done   chan struct{}
}

func (m *memory) Get(key cache.Key) (cache.Item, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return cache.Item{}, cache.ErrClosed
	}
	if key.Name == "" {
		return cache.Item{}, cache.ErrInvalidKey
	}
	item, ok := m.items[key]
	if ok && expired(item, time.Now()) {
		m.expire(key)
		ok = false
	}
	if !ok {
		m.stats.Misses++
		return cache.Item{}, cache.ErrNotFound
	}
	m.stats.Hits++
	return item, nil
}

func (m *memory) Set(key cache.Key, value any, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return cache.ErrClosed
	}
	if key.Name == "" {
		return cache.ErrInvalidKey
	}
	if ttl != cache.NoExpiration && ttl <= 0 {
		return cache.ErrInvalidExpiration
	}
	now := time.Now()
	if previous, ok := m.items[key]; ok && expired(previous, now) {
		m.expire(key)
	}
	item := cache.Item{Key: key, Value: value, CreatedAt: now, TTL: ttl}
	if ttl != cache.NoExpiration {
		item.ExpiresAt = now.Add(ttl)
	}
	m.items[key] = item
	m.stats.Sets++
	return nil
}

func (m *memory) Delete(key cache.Key) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return cache.ErrClosed
	}
	if key.Name == "" {
		return cache.ErrInvalidKey
	}
	item, ok := m.items[key]
	if ok && expired(item, time.Now()) {
		m.expire(key)
		ok = false
	}
	if !ok {
		return cache.ErrNotFound
	}
	delete(m.items, key)
	m.stats.Deletes++
	return nil
}

func (m *memory) All(namespace string) ([]cache.Item, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, cache.ErrClosed
	}
	now := time.Now()
	items := make([]cache.Item, 0)
	for key, item := range m.items {
		if key.Namespace != namespace {
			continue
		}
		if expired(item, now) {
			m.expire(key)
			continue
		}
		items = append(items, item)
	}
	slices.SortFunc(items, func(a, b cache.Item) int { return strings.Compare(a.Key.Name, b.Key.Name) })
	return items, nil
}

func (m *memory) DeleteAll(namespace string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return 0, cache.ErrClosed
	}
	now := time.Now()
	count := 0
	for key, item := range m.items {
		if key.Namespace != namespace {
			continue
		}
		if expired(item, now) {
			m.expire(key)
			continue
		}
		delete(m.items, key)
		count++
	}
	m.stats.Deletes += uint64(count)
	return count, nil
}

func (m *memory) Stats() (cache.Statistics, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return cache.Statistics{}, cache.ErrClosed
	}
	m.sweep(time.Now())
	stats := m.stats
	stats.ExpirationsTracked = true
	stats.Entries = uint64(len(m.items))
	return stats, nil
}

func (m *memory) Namespaces() ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, cache.ErrClosed
	}
	m.sweep(time.Now())
	seen := make(map[string]struct{})
	for key := range m.items {
		seen[key.Namespace] = struct{}{}
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	slices.Sort(names)
	return names, nil
}

func (m *memory) Close() error {
	m.mu.Lock()
	if !m.closed {
		m.closed = true
		m.items = nil
		close(m.stop)
	}
	m.mu.Unlock()
	<-m.done
	return nil
}

func expired(item cache.Item, now time.Time) bool {
	return !item.ExpiresAt.IsZero() && !now.Before(item.ExpiresAt)
}

// All expiration checks and removals happen under mu, so an intervening Set
// cannot be deleted based on an earlier expiration snapshot.
func (m *memory) expire(key cache.Key) {
	delete(m.items, key)
	m.stats.Expirations++
}

func (m *memory) sweep(now time.Time) {
	for key, item := range m.items {
		if expired(item, now) {
			m.expire(key)
		}
	}
}

func (m *memory) run(interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer close(m.done)
	defer ticker.Stop()
	for {
		select {
		case <-m.stop:
			return
		case now := <-ticker.C:
			m.mu.Lock()
			m.sweep(now)
			m.mu.Unlock()
		}
	}
}

// PayloadBytes measures string and byte-slice contents without traversing
// application-owned objects or invoking user-supplied serialization methods.
func (m *memory) PayloadBytes() (uint64, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return 0, false
	}
	m.sweep(time.Now())
	var total uint64
	for _, item := range m.items {
		switch v := item.Value.(type) {
		case string:
			total += uint64(len(v))
		case []byte:
			total += uint64(len(v))
		case nil:
		default:
			return 0, false
		}
	}
	return total, true
}
