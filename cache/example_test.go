package cache_test

import (
	"fmt"
	"time"

	"github.com/gomnium/gomnium/cache"
	"github.com/gomnium/gomnium/cache/memory"
)

func ExampleNew() {
	m, err := cache.New(memory.Name, memory.Options{})
	if err != nil {
		panic(err)
	}
	defer m.Close()
	if err := m.Set("answer", 42, time.Minute); err != nil {
		panic(err)
	}
	item, err := m.Get("answer")
	if err != nil {
		panic(err)
	}
	fmt.Println(item.Value)
	// Output: 42
}

func ExampleManager_Namespace() {
	m, err := cache.New(memory.Name, memory.Options{GCInterval: -1})
	if err != nil {
		panic(err)
	}
	defer m.Close()
	http, scheduler := m.Namespace("http"), m.Namespace("scheduler")
	if err := http.Set("status", "ready", cache.NoExpiration); err != nil {
		panic(err)
	}
	if err := scheduler.Set("status", "waiting", cache.NoExpiration); err != nil {
		panic(err)
	}
	if _, err := http.DeleteAll(); err != nil {
		panic(err)
	}
	item, err := scheduler.Get("status")
	if err != nil {
		panic(err)
	}
	fmt.Println(item.Value)
	// Output: waiting
}

func ExampleSetDefault() {
	m, err := cache.New(memory.Name, memory.Options{})
	if err != nil {
		panic(err)
	}
	defer m.Close()
	cache.SetDefault(m)
	defer cache.SetDefault(nil)
	shared, err := cache.Default()
	if err != nil {
		panic(err)
	}
	fmt.Println(shared == m)
	// Output: true
}

func ExampleNewManager() {
	p, err := memory.New(memory.Options{GCInterval: -1})
	if err != nil {
		panic(err)
	}
	m, err := cache.NewManager(p)
	if err != nil {
		_ = p.Close()
		panic(err)
	}
	defer m.Close()
	if err := m.SetDefaultExpiration(10 * time.Minute); err != nil {
		panic(err)
	}
	if err := m.Set("key", "value", cache.DefaultExpiration); err != nil {
		panic(err)
	}
	item, err := m.Get("key")
	if err != nil {
		panic(err)
	}
	fmt.Println(item.TTL)
	// Output: 10m0s
}

func ExampleManager_Namespaces() {
	m, err := cache.New(memory.Name, memory.Options{GCInterval: -1})
	if err != nil {
		panic(err)
	}
	defer m.Close()
	for _, ns := range []string{"sessions", "", "http"} {
		if err := m.Namespace(ns).Set("status", "ready", cache.NoExpiration); err != nil {
			panic(err)
		}
	}
	names, err := m.Namespaces()
	if err != nil {
		panic(err)
	}
	for _, ns := range names {
		items, err := m.Namespace(ns).All()
		if err != nil {
			panic(err)
		}
		fmt.Printf("%q: %d\n", ns, len(items))
	}
	// Output:
	// "": 1
	// "http": 1
	// "sessions": 1
}

func ExampleRegister() {
	// A custom provider factory can adapt an existing implementation to its own
	// application options. A new storage engine returns its own Provider here.
	type options struct{ CleanupEvery time.Duration }
	factory := func(o options) (cache.Provider, error) {
		return memory.New(memory.Options{GCInterval: o.CleanupEvery})
	}
	// Unique only because examples can run repeatedly in one test process.
	name := fmt.Sprintf("example-local-%d", registrationID.Add(1))
	if err := cache.Register(name, factory, nil); err != nil {
		panic(err)
	}
	m, err := cache.New(name, options{CleanupEvery: -1})
	if err != nil {
		panic(err)
	}
	defer m.Close()
	if err := m.Namespace("custom").Set("answer", 42, cache.NoExpiration); err != nil {
		panic(err)
	}
	item, err := m.Namespace("custom").Get("answer")
	if err != nil {
		panic(err)
	}
	fmt.Println(item.Value)
	// Output: 42
}
