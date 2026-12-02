package cache_test

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gomnium/gomnium/cache"
	"github.com/gomnium/gomnium/cache/memory"
	"github.com/gomnium/gomnium/registry"
)

func newCache(t *testing.T) *cache.Manager {
	t.Helper()
	m, err := cache.New(memory.Name, memory.Options{GCInterval: -1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { check(t, m.Close()) })
	return m
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

var registrationID atomic.Uint64

func TestManagerNamespacesAndTTL(t *testing.T) {
	m := newCache(t)
	a, b := m.Namespace("a_b"), m.Namespace("a")
	check(t, m.Set("a_b_c", "root", cache.DefaultExpiration))
	check(t, a.Set("c", "a_b", cache.NoExpiration))
	check(t, b.Set("b_c", "a", time.Hour))
	for _, tc := range []struct {
		m          *cache.Manager
		key, value string
	}{{m, "a_b_c", "root"}, {a, "c", "a_b"}, {b, "b_c", "a"}} {
		item, err := tc.m.Get(tc.key)
		check(t, err)
		if item.Value != tc.value {
			t.Fatalf("wrong namespace: %+v", item)
		}
	}
	item, err := m.Get("a_b_c")
	check(t, err)
	if item.TTL != time.Hour {
		t.Fatalf("default TTL = %v", item.TTL)
	}
	check(t, a.SetDefaultExpiration(2*time.Hour))
	check(t, b.Set("default", "new", cache.DefaultExpiration))
	item, err = b.Get("default")
	check(t, err)
	if item.TTL != 2*time.Hour {
		t.Fatalf("shared default TTL = %v", item.TTL)
	}
	item, err = m.Get("a_b_c")
	check(t, err)
	if item.TTL != time.Hour {
		t.Fatal("changing default changed existing TTL")
	}
	for _, ttl := range []time.Duration{0, -2} {
		if !errors.Is(m.SetDefaultExpiration(ttl), cache.ErrInvalidExpiration) {
			t.Fatal("invalid default accepted")
		}
	}
	check(t, m.SetDefaultExpiration(cache.NoExpiration))
	check(t, m.Set("forever", nil, cache.DefaultExpiration))
	item, err = m.Get("forever")
	check(t, err)
	if item.TTL != cache.NoExpiration || !item.ExpiresAt.IsZero() {
		t.Fatal("NoExpiration not resolved")
	}
	// Absolute namespace selection and explicit return to root.
	item, err = a.Namespace("a").Get("b_c")
	check(t, err)
	if item.Value != "a" {
		t.Fatal("namespaces nested unexpectedly")
	}
	_, err = a.Namespace("").Get("a_b_c")
	check(t, err)
	items, err := b.All()
	check(t, err)
	if len(items) != 2 {
		t.Fatalf("namespace items: %+v", items)
	}
	check(t, b.Delete("default"))
	count, err := a.DeleteAll()
	check(t, err)
	if count != 1 {
		t.Fatalf("deleted %d; want 1", count)
	}
	items, err = a.All()
	check(t, err)
	if len(items) != 0 {
		t.Fatal("namespace was not cleared")
	}
	_, err = b.Get("b_c")
	check(t, err)
	count, err = m.DeleteAll()
	check(t, err)
	if count != 2 {
		t.Fatalf("deleted %d; want 2", count)
	}
	_, err = b.Get("b_c")
	check(t, err)
	stats, err := a.Stats()
	check(t, err)
	if stats.Entries != 1 {
		t.Fatalf("Stats should include other namespaces: %+v", stats)
	}
	check(t, b.Delete("b_c"))
	if !errors.Is(b.Delete("b_c"), cache.ErrNotFound) {
		t.Fatal("missing deletion lost error")
	}
	if !errors.Is(b.Set("", 1, time.Hour), cache.ErrInvalidKey) {
		t.Fatal("empty key accepted")
	}
	if !errors.Is(b.Set("bad", 1, -2), cache.ErrInvalidExpiration) {
		t.Fatal("invalid TTL accepted")
	}
	check(t, a.Close())
	if _, err := b.Get("b_c"); !errors.Is(err, cache.ErrClosed) {
		t.Fatal("view close did not close instance")
	}
}

func TestDefaultSharingAndOwnership(t *testing.T) {
	cache.SetDefault(nil)
	t.Cleanup(func() { cache.SetDefault(nil) })
	if m, err := cache.Default(); m != nil || !errors.Is(err, cache.ErrNoDefault) {
		t.Fatalf("%v, %v", m, err)
	}
	a, b := newCache(t), newCache(t)
	cache.SetDefault(a)
	for i := 0; i < 5; i++ {
		m, err := cache.Default()
		check(t, err)
		if m != a {
			t.Fatal("Default did not return exact instance")
		}
		check(t, m.Namespace("shared").Set("key", i, cache.NoExpiration))
	}
	item, err := a.Namespace("shared").Get("key")
	check(t, err)
	if item.Value != 4 {
		t.Fatal("default not shared")
	}
	if _, err := b.Namespace("shared").Get("key"); !errors.Is(err, cache.ErrNotFound) {
		t.Fatal("independent caches shared storage")
	}
	cache.SetDefault(b)
	check(t, a.Set("still-open", true, cache.NoExpiration))
	cache.SetDefault(nil)
	check(t, b.Set("still-open", true, cache.NoExpiration))
	cache.SetDefault(a)
	check(t, a.Close())
	m, err := cache.Default()
	check(t, err)
	if m != a {
		t.Fatal("Default recreated a closed instance")
	}
	if _, err := m.Get("key"); !errors.Is(err, cache.ErrClosed) {
		t.Fatal("closed default remained usable")
	}
}

func TestConcurrentManagerAndDefault(t *testing.T) {
	a, b := newCache(t), newCache(t)
	t.Cleanup(func() { cache.SetDefault(nil) })
	var wg sync.WaitGroup
	for worker := 0; worker < 8; worker++ {
		wg.Go(func() {
			for i := 0; i < 100; i++ {
				m := a
				if i%2 == 0 {
					m = b
				}
				cache.SetDefault(m)
				shared, err := cache.Default()
				if err != nil {
					t.Error(err)
					return
				}
				if err := shared.SetDefaultExpiration(time.Duration(i+1) * time.Hour); err != nil {
					t.Error(err)
				}
				ns := shared.Namespace(fmt.Sprint(worker))
				if err := ns.Set("item", i, cache.DefaultExpiration); err != nil {
					t.Error(err)
				}
				if _, err := ns.Get("item"); err != nil {
					t.Error(err)
				}
				if _, err := ns.All(); err != nil {
					t.Error(err)
				}
				if _, err := ns.Stats(); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
}

func TestRegistrationAndIndependentCreation(t *testing.T) {
	name := strings.ToLower(fmt.Sprintf("%s-%d", t.Name(), registrationID.Add(1)))
	var calls atomic.Int64
	type options struct{ Value int }
	factory := func(o options) (cache.Provider, error) {
		calls.Add(1)
		p, err := memory.New(memory.Options{GCInterval: -1})
		if err != nil {
			return nil, err
		}
		if err := p.Set(cache.Key{Name: "configured"}, o.Value, cache.NoExpiration); err != nil {
			_ = p.Close()
			return nil, err
		}
		return p, nil
	}
	check(t, cache.Register(name, factory, nil))
	if calls.Load() != 0 {
		t.Fatal("registration created an instance")
	}
	if !errors.Is(cache.Register(name, factory, nil), registry.ErrDuplicate) {
		t.Fatal("duplicate accepted")
	}
	names := cache.Providers()
	if !slices.IsSorted(names) || !slices.Contains(names, name) || !slices.Contains(names, memory.Name) {
		t.Fatalf("names: %v", names)
	}
	names[0] = "mutated"
	if reflect.DeepEqual(names, cache.Providers()) {
		t.Fatal("mutable registry names")
	}
	a, err := cache.New(name, options{Value: 1})
	check(t, err)
	t.Cleanup(func() { check(t, a.Close()) })
	b, err := cache.New(name, options{Value: 2})
	check(t, err)
	t.Cleanup(func() { check(t, b.Close()) })
	if a == b || calls.Load() != 2 {
		t.Fatal("creation reused an instance")
	}
	for i, m := range []*cache.Manager{a, b} {
		item, err := m.Get("configured")
		check(t, err)
		if item.Value != i+1 {
			t.Fatal("later options ignored")
		}
	}
	if m, err := cache.New("not-registered", options{}); m != nil || !errors.Is(err, registry.ErrNotFound) {
		t.Fatalf("%v, %v", m, err)
	}
	if m, err := cache.New(name, nil); m != nil || !errors.Is(err, registry.ErrInvalidOptions) {
		t.Fatalf("%v, %v", m, err)
	}
	check(t, cache.Register(name+"-nil", func(options) (cache.Provider, error) { return nil, nil }, nil))
	if m, err := cache.New(name+"-nil", options{}); m != nil || !errors.Is(err, cache.ErrInvalidProvider) {
		t.Fatalf("%v, %v", m, err)
	}
	sentinel := errors.New("constructor failed")
	check(t, cache.Register(name+"-error", func(options) (cache.Provider, error) { return nil, sentinel }, nil))
	if m, err := cache.New(name+"-error", options{}); m != nil || !errors.Is(err, sentinel) {
		t.Fatalf("%v, %v", m, err)
	}
	cache.MustRegister(name+"-must", factory, nil)
	defer func() {
		if recovered := recover(); recovered == nil {
			t.Error("MustRegister did not panic")
		}
	}()
	cache.MustRegister(name+"-must", factory, nil)
}

// This fake implements the contract independently for error propagation tests.
type failingProvider struct {
	err    error
	closes atomic.Int64
}

func (p *failingProvider) Get(cache.Key) (cache.Item, error)       { return cache.Item{}, p.err }
func (p *failingProvider) Set(cache.Key, any, time.Duration) error { return p.err }
func (p *failingProvider) Delete(cache.Key) error                  { return p.err }
func (p *failingProvider) All(string) ([]cache.Item, error)        { return nil, p.err }
func (p *failingProvider) DeleteAll(string) (int, error)           { return 2, p.err }
func (p *failingProvider) Stats() (cache.Statistics, error)        { return cache.Statistics{}, p.err }
func (p *failingProvider) Namespaces() ([]string, error)           { return nil, p.err }
func (p *failingProvider) Close() error                            { p.closes.Add(1); return p.err }

func TestDirectConstructionAndErrors(t *testing.T) {
	for _, p := range []cache.Provider{nil, (*failingProvider)(nil)} {
		if m, err := cache.NewManager(p); m != nil || !errors.Is(err, cache.ErrInvalidProvider) {
			t.Fatalf("%v, %v", m, err)
		}
	}
	sentinel := errors.New("backend unavailable")
	p := &failingProvider{err: sentinel}
	m, err := cache.NewManager(p)
	check(t, err)
	_, getErr := m.Get("key")
	_, listErr := m.All()
	count, deleteAllErr := m.DeleteAll()
	if count != 2 {
		t.Fatalf("lost partial deletion count: %d", count)
	}
	_, statsErr := m.Stats()
	_, namespacesErr := m.Namespaces()
	for _, err := range []error{getErr, listErr, deleteAllErr, statsErr, namespacesErr, m.Set("key", 1, cache.DefaultExpiration), m.Delete("key")} {
		if !errors.Is(err, sentinel) {
			t.Fatalf("lost backend error: %v", err)
		}
	}
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Go(func() {
			if !errors.Is(m.Namespace("view").Close(), sentinel) {
				t.Error("lost close error")
			}
		})
	}
	wg.Wait()
	if p.closes.Load() != 1 {
		t.Fatalf("provider closed %d times", p.closes.Load())
	}
}
