package memory

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/gomnium/gomnium/cache"
	"github.com/gomnium/gomnium/cache/cachetest"
	"github.com/gomnium/gomnium/registry"
)

func TestContract(t *testing.T) {
	for _, interval := range []time.Duration{-1, 0, time.Millisecond} {
		t.Run(interval.String(), func(t *testing.T) {
			cachetest.Run(t, func(t *testing.T) cache.Provider {
				p, err := New(Options{GCInterval: interval})
				if err != nil {
					t.Fatal(err)
				}
				return p
			})
		})
	}
}

func TestCleanupWorkerAndClose(t *testing.T) {
	p, err := New(Options{GCInterval: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	m := p.(*memory)
	t.Cleanup(func() { _ = m.Close() })
	key := cache.Key{Name: "expires"}
	if err := p.Set(key, "old", time.Nanosecond); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		// Inspect storage directly: calling Stats/Get would mask a broken worker.
		m.mu.Lock()
		remaining, expirations := len(m.items), m.stats.Expirations
		m.mu.Unlock()
		if remaining == 0 && expirations == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("cleanup worker did not reclaim expired item")
		}
		time.Sleep(time.Millisecond)
	}
	if err := m.Set(key, "replacement", cache.NoExpiration); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	item, err := m.Get(key)
	if err != nil || item.Value != "replacement" {
		t.Fatalf("replacement was swept: %+v, %v", item, err)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-m.done:
	default:
		t.Fatal("Close returned before worker stopped")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.items != nil {
		t.Fatal("Close retained cached values")
	}
}

func TestExpirationBoundary(t *testing.T) {
	now := time.Now()
	item := cache.Item{ExpiresAt: now}
	if expired(item, now.Add(-time.Nanosecond)) || !expired(item, now) || !expired(item, now.Add(time.Nanosecond)) || expired(cache.Item{}, now) {
		t.Fatal("incorrect expiration boundary")
	}
}

func TestDynamicOptions(t *testing.T) {
	for _, options := range []any{Options{}, Options{GCInterval: -1}, map[string]any{}, map[string]any(nil), map[string]any{"gc_interval": "-1ns"}, map[string]any{"gc_interval": time.Millisecond}} {
		m, err := cache.New(Name, options)
		if err != nil {
			t.Fatalf("%T: %v", options, err)
		}
		if err := m.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for _, options := range []any{nil, &Options{}, true, map[string]any{"unknown": 1}, map[string]any{"gc_interval": "broken"}, map[string]any{"gc_interval": 1}, map[string]any{"gc_interval": nil}} {
		m, err := cache.New(Name, options)
		if m != nil || !errors.Is(err, registry.ErrInvalidOptions) {
			t.Fatalf("%T: manager %v, error %v", options, m, err)
		}
	}
}

func TestArbitraryValuesAndStatisticsCapability(t *testing.T) {
	p, err := New(Options{GCInterval: -1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	values := []any{func() {}, make(chan int), map[string]int{"n": 1}, new(int)}
	for i, value := range values {
		key := cache.Key{Name: fmt.Sprint(i)}
		if err := p.Set(key, value, cache.NoExpiration); err != nil {
			t.Fatal(err)
		}
		item, err := p.Get(key)
		if err != nil {
			t.Fatal(err)
		}
		if reflect.ValueOf(item.Value).Pointer() != reflect.ValueOf(value).Pointer() {
			t.Fatal("Memory changed value identity")
		}
	}
	stats, err := p.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if !stats.ExpirationsTracked {
		t.Fatal("Memory must report exact expirations")
	}
}
