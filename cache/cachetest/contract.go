// Package cachetest supplies reusable behavioral tests for Cache providers.
// Import it from provider tests, not production code.
package cachetest

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/gomnium/gomnium/cache"
)

// Run checks the public Provider contract. newProvider must return a fresh,
// empty instance on every call. The suite owns and closes each instance; provider
// authors can register additional cleanup with t.Cleanup. No network or context
// assumptions are made. Run with -race to check synchronization as well.
func Run(t *testing.T, newProvider func(*testing.T) cache.Provider) {
	t.Helper()
	fresh := func(t *testing.T) cache.Provider {
		t.Helper()
		p := newProvider(t)
		t.Cleanup(func() { must(t, p.Close()) })
		return p
	}
	t.Run("CRUDAndMetadata", func(t *testing.T) {
		p := fresh(t)
		key := cache.Key{Name: "name"}
		item, err := p.Get(key)
		is(t, err, cache.ErrNotFound)
		equal(t, item, cache.Item{})
		is(t, p.Delete(key), cache.ErrNotFound)
		before := time.Now()
		must(t, p.Set(key, "value", time.Hour))
		item, err = p.Get(key)
		must(t, err)
		equal(t, item.Key, key)
		equal(t, item.Value, "value")
		equal(t, item.TTL, time.Hour)
		if item.CreatedAt.Before(before) || item.CreatedAt.After(time.Now()) || !item.ExpiresAt.Equal(item.CreatedAt.Add(time.Hour)) {
			t.Fatalf("invalid metadata: %+v", item)
		}
		item.Value = "local change"
		again, err := p.Get(key)
		must(t, err)
		equal(t, again.Value, "value")
		must(t, p.Set(key, nil, cache.NoExpiration))
		replaced, err := p.Get(key)
		must(t, err)
		equal(t, replaced.Value, nil)
		equal(t, replaced.TTL, cache.NoExpiration)
		if replaced.CreatedAt.Before(item.CreatedAt) || !replaced.ExpiresAt.IsZero() {
			t.Fatalf("overwrite did not replace metadata: %+v", replaced)
		}
		must(t, p.Delete(key))
		_, err = p.Get(key)
		is(t, err, cache.ErrNotFound)
		items, err := p.All("")
		must(t, err)
		equal(t, items, []cache.Item{})
	})
	t.Run("NamespaceIsolationAndSnapshots", func(t *testing.T) {
		p := fresh(t)
		keys := []cache.Key{
			{Namespace: "a_b", Name: "c"}, {Namespace: "a", Name: "b_c"},
			{Namespace: "a", Name: "b_a"}, {Namespace: "a", Name: "other"},
			{Name: "a_b_c"}, {Namespace: "雪\x00:_", Name: "空\x00:_"},
		}
		for i, key := range keys {
			must(t, p.Set(key, i, cache.NoExpiration))
		}
		for i, key := range keys {
			item, err := p.Get(key)
			must(t, err)
			equal(t, item.Value, i)
		}
		items, err := p.All("a")
		must(t, err)
		equal(t, len(items), 3)
		equal(t, items[0].Key, keys[2])
		equal(t, items[1].Key, keys[1])
		equal(t, items[2].Key, keys[3])
		items[0].Key.Name = "mutated"
		items[0].Value = 999
		again, err := p.All("a")
		must(t, err)
		equal(t, len(again), 3)
		equal(t, again[0].Key, keys[2])
		equal(t, again[0].Value, 2)
		count, err := p.DeleteAll("a")
		must(t, err)
		equal(t, count, 3)
		count, err = p.DeleteAll("a")
		must(t, err)
		equal(t, count, 0)
		for _, key := range []cache.Key{keys[0], keys[4], keys[5]} {
			_, err := p.Get(key)
			must(t, err)
		}
		items, err = p.All("unknown")
		must(t, err)
		equal(t, items, []cache.Item{})
	})
	t.Run("NamespaceEnumeration", func(t *testing.T) {
		p := fresh(t)
		names, err := p.Namespaces()
		must(t, err)
		equal(t, names, []string{})
		for _, ns := range []string{"", "A", "a", "a_b", "雪\x00:*?[]", "expiring"} {
			must(t, p.Set(cache.Key{Namespace: ns, Name: "Key"}, ns, cache.NoExpiration))
			must(t, p.Set(cache.Key{Namespace: ns, Name: "key"}, ns+"lower", cache.NoExpiration))
		}
		names, err = p.Namespaces()
		must(t, err)
		equal(t, names, []string{"", "A", "a", "a_b", "expiring", "雪\x00:*?[]"})
		names[0] = "mutated"
		for _, ns := range []string{"", "A", "a", "a_b", "雪\x00:*?[]", "expiring"} {
			item, err := p.Get(cache.Key{Namespace: ns, Name: "Key"})
			must(t, err)
			equal(t, item.Value, ns)
			item, err = p.Get(cache.Key{Namespace: ns, Name: "key"})
			must(t, err)
			equal(t, item.Value, ns+"lower")
		}
		must(t, p.Delete(cache.Key{Namespace: "A", Name: "Key"}))
		must(t, p.Delete(cache.Key{Namespace: "A", Name: "key"}))
		count, err := p.DeleteAll("")
		must(t, err)
		equal(t, count, 2)
		for _, name := range []string{"Key", "key"} {
			must(t, p.Set(cache.Key{Namespace: "expiring", Name: name}, nil, time.Nanosecond))
		}
		time.Sleep(2 * time.Millisecond)
		names, err = p.Namespaces()
		must(t, err)
		equal(t, names, []string{"a", "a_b", "雪\x00:*?[]"})
		// The Manager delegates globally even through a selected namespace.
		m, err := cache.NewManager(p)
		must(t, err)
		names, err = m.Namespace("a").Namespaces()
		must(t, err)
		equal(t, names, []string{"a", "a_b", "雪\x00:*?[]"})
		for _, ns := range names {
			items, err := m.Namespace(ns).All()
			must(t, err)
			equal(t, len(items), 2)
			for _, item := range items {
				equal(t, item.Key.Namespace, ns)
			}
		}
	})
	t.Run("LiteralNamespaceNames", func(t *testing.T) {
		p := fresh(t)
		for _, ns := range []string{"x*", "x?", "x[", "x\\", "X*", "x*longer"} {
			must(t, p.Set(cache.Key{Namespace: ns, Name: "key"}, ns, cache.NoExpiration))
		}
		for _, ns := range []string{"x*", "x?", "x[", "x\\", "X*", "x*longer"} {
			items, err := p.All(ns)
			must(t, err)
			equal(t, len(items), 1)
			equal(t, items[0].Value, ns)
			count, err := p.DeleteAll(ns)
			must(t, err)
			equal(t, count, 1)
		}
	})
	t.Run("SharedDefault", func(t *testing.T) {
		a, err := cache.NewManager(fresh(t))
		must(t, err)
		b, err := cache.NewManager(fresh(t))
		must(t, err)
		cache.SetDefault(a)
		t.Cleanup(func() { cache.SetDefault(nil) })
		shared, err := cache.Default()
		must(t, err)
		equal(t, shared == a, true)
		must(t, shared.Namespace("shared").Set("key", 42, cache.DefaultExpiration))
		item, err := a.Namespace("shared").Get("key")
		must(t, err)
		equal(t, item.Value, 42)
		equal(t, item.TTL, time.Hour)
		_, err = b.Namespace("shared").Get("key")
		is(t, err, cache.ErrNotFound)
		cache.SetDefault(b)
		must(t, a.Set("still-open", true, cache.NoExpiration))
		cache.SetDefault(nil)
		must(t, b.Set("still-open", true, cache.NoExpiration))
		cache.SetDefault(a)
		must(t, a.Close())
		shared, err = cache.Default()
		must(t, err)
		equal(t, shared == a, true)
		_, err = shared.Get("key")
		is(t, err, cache.ErrClosed)
	})
	t.Run("ExpirationOnEveryPath", func(t *testing.T) {
		for _, operation := range []string{"get", "delete", "list", "delete-all", "stats", "namespaces", "overwrite"} {
			t.Run(operation, func(t *testing.T) {
				p := fresh(t)
				key := cache.Key{Namespace: "ttl", Name: "short"}
				must(t, p.Set(key, "old", time.Nanosecond))
				time.Sleep(time.Millisecond)
				switch operation {
				case "get":
					item, err := p.Get(key)
					is(t, err, cache.ErrNotFound)
					equal(t, item, cache.Item{})
				case "delete":
					is(t, p.Delete(key), cache.ErrNotFound)
				case "list":
					items, err := p.All("ttl")
					must(t, err)
					equal(t, items, []cache.Item{})
				case "delete-all":
					count, err := p.DeleteAll("ttl")
					must(t, err)
					equal(t, count, 0)
				case "stats":
					stats, err := p.Stats()
					must(t, err)
					equal(t, stats.Entries, uint64(0))
				case "namespaces":
					names, err := p.Namespaces()
					must(t, err)
					equal(t, names, []string{})
				case "overwrite":
					must(t, p.Set(key, "new", cache.NoExpiration))
					item, err := p.Get(key)
					must(t, err)
					equal(t, item.Value, "new")
				}
				stats, err := p.Stats()
				must(t, err)
				if stats.ExpirationsTracked {
					equal(t, stats.Expirations, uint64(1))
				} else {
					equal(t, stats.Expirations, uint64(0))
				}
				equal(t, stats.Deletes, uint64(0))
				again, err := p.Stats()
				must(t, err)
				equal(t, again, stats)
			})
		}
	})
	t.Run("OverwriteResetsTTL", func(t *testing.T) {
		p := fresh(t)
		key := cache.Key{Name: "replace"}
		must(t, p.Set(key, "old", time.Nanosecond))
		must(t, p.Set(key, "new", time.Hour))
		time.Sleep(time.Millisecond)
		item, err := p.Get(key)
		must(t, err)
		equal(t, item.Value, "new")
		equal(t, item.TTL, time.Hour)
	})
	t.Run("Statistics", func(t *testing.T) {
		p := fresh(t)
		key := cache.Key{Name: "a"}
		stats, err := p.Stats()
		must(t, err)
		equal(t, stats, cache.Statistics{ExpirationsTracked: stats.ExpirationsTracked})
		must(t, p.Set(key, 1, cache.NoExpiration))
		must(t, p.Set(key, 2, cache.NoExpiration))
		_, err = p.Get(key)
		must(t, err)
		_, err = p.Get(cache.Key{Name: "absent"})
		is(t, err, cache.ErrNotFound)
		_, err = p.All("")
		must(t, err)
		must(t, p.Delete(key))
		must(t, p.Set(cache.Key{Name: "b"}, 2, cache.NoExpiration))
		must(t, p.Set(cache.Key{Name: "c"}, 3, cache.NoExpiration))
		_, err = p.DeleteAll("")
		must(t, err)
		stats, err = p.Stats()
		must(t, err)
		equal(t, stats, cache.Statistics{Sets: 4, Hits: 1, Misses: 1, Deletes: 3, ExpirationsTracked: stats.ExpirationsTracked})
		// Missing-key traffic does not allocate per-key statistics records.
		for i := 0; i < 20; i++ {
			_, _ = p.Get(cache.Key{Name: fmt.Sprint(i)})
		}
		stats, err = p.Stats()
		must(t, err)
		equal(t, stats.Misses, uint64(21))
		equal(t, stats.Entries, uint64(0))
	})
	t.Run("InvalidArgumentsPreserveDataAndCounters", func(t *testing.T) {
		p := fresh(t)
		key := cache.Key{Name: "valid"}
		must(t, p.Set(key, "unchanged", cache.NoExpiration))
		is(t, p.Set(cache.Key{}, "bad", time.Hour), cache.ErrInvalidKey)
		_, err := p.Get(cache.Key{})
		is(t, err, cache.ErrInvalidKey)
		is(t, p.Delete(cache.Key{}), cache.ErrInvalidKey)
		for _, ttl := range []time.Duration{0, -2, -time.Hour} {
			is(t, p.Set(key, "bad", ttl), cache.ErrInvalidExpiration)
		}
		stats, err := p.Stats()
		must(t, err)
		equal(t, stats, cache.Statistics{Entries: 1, Sets: 1, ExpirationsTracked: stats.ExpirationsTracked})
		item, err := p.Get(key)
		must(t, err)
		equal(t, item.Value, "unchanged")
	})
	t.Run("IndependentInstances", func(t *testing.T) {
		a, b := fresh(t), fresh(t)
		key := cache.Key{Name: "same"}
		must(t, a.Set(key, "a", cache.NoExpiration))
		_, err := b.Get(key)
		is(t, err, cache.ErrNotFound)
		must(t, b.Set(key, "b", cache.NoExpiration))
		must(t, a.Close())
		item, err := b.Get(key)
		must(t, err)
		equal(t, item.Value, "b")
	})
	t.Run("Close", func(t *testing.T) {
		p := fresh(t)
		must(t, p.Set(cache.Key{Name: "item"}, "value", cache.NoExpiration))
		var wg sync.WaitGroup
		for i := 0; i < 8; i++ {
			wg.Go(func() { must(t, p.Close()) })
		}
		wg.Wait()
		for _, key := range []cache.Key{{Name: "item"}, {}} {
			item, err := p.Get(key)
			is(t, err, cache.ErrClosed)
			equal(t, item, cache.Item{})
			is(t, p.Set(key, "value", 0), cache.ErrClosed)
			is(t, p.Delete(key), cache.ErrClosed)
		}
		names, err := p.Namespaces()
		is(t, err, cache.ErrClosed)
		equal(t, names, []string(nil))
		items, err := p.All("")
		is(t, err, cache.ErrClosed)
		equal(t, items, []cache.Item(nil))
		count, err := p.DeleteAll("")
		is(t, err, cache.ErrClosed)
		equal(t, count, 0)
		stats, err := p.Stats()
		is(t, err, cache.ErrClosed)
		equal(t, stats, cache.Statistics{})
	})
	for _, closeDuringUse := range []bool{false, true} {
		t.Run(fmt.Sprintf("ConcurrentOperations-close=%v", closeDuringUse), func(t *testing.T) {
			p := fresh(t)
			var closedErr error
			if closeDuringUse {
				closedErr = cache.ErrClosed
			}
			var wg sync.WaitGroup
			start := make(chan struct{})
			for worker := 0; worker < 8; worker++ {
				wg.Go(func() {
					<-start
					for i := 0; i < 50; i++ {
						key := cache.Key{Namespace: fmt.Sprint(worker % 2), Name: fmt.Sprint(i % 5)}
						allowed(t, p.Set(key, i, time.Millisecond), closedErr)
						_, err := p.Get(key)
						allowed(t, err, cache.ErrNotFound, closedErr)
						allowed(t, p.Delete(key), cache.ErrNotFound, closedErr)
						_, err = p.All(key.Namespace)
						allowed(t, err, closedErr)
						_, err = p.DeleteAll(key.Namespace)
						allowed(t, err, closedErr)
						_, err = p.Stats()
						allowed(t, err, closedErr)
						_, err = p.Namespaces()
						allowed(t, err, closedErr)
					}
				})
			}
			close(start)
			if closeDuringUse {
				wg.Go(func() { must(t, p.Close()) })
			}
			wg.Wait()
		})
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func is(t *testing.T, err, target error) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Errorf("error = %v; want %v", err, target)
	}
}

func equal(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v; want %#v", got, want)
	}
}

func allowed(t *testing.T, err error, targets ...error) {
	t.Helper()
	if err == nil {
		return
	}
	for _, target := range targets {
		if errors.Is(err, target) {
			return
		}
	}
	t.Errorf("unexpected error: %v", err)
}
