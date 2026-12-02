// Package cache provides provider-based caches with explicit instance ownership,
// namespace views, default expiration, and optional application-wide sharing.
package cache

import (
	"errors"
	"reflect"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gomnium/gomnium/registry"
)

const (
	// DefaultExpiration asks a Manager to use its default TTL (initially one hour).
	// Providers receive only a positive TTL or NoExpiration.
	DefaultExpiration time.Duration = 0
	// NoExpiration keeps an item until explicitly removed or backend eviction.
	NoExpiration time.Duration = -1
)

var (
	ErrNotFound          = errors.New("cache: item not found")
	ErrClosed            = errors.New("cache: instance closed")
	ErrInvalidKey        = errors.New("cache: key name is empty")
	ErrInvalidExpiration = errors.New("cache: expiration must be positive or NoExpiration")
	ErrInvalidProvider   = errors.New("cache: nil provider")
	ErrNoDefault         = errors.New("cache: no default instance configured")
)

// Key separates namespaces from names without concatenation or escaping.
// Names must be nonempty; namespaces may be empty. Both are case sensitive,
// arbitrary strings. Providers must preserve the pair exactly.
type Key struct {
	Namespace string
	Name      string
}

// Item is a metadata snapshot. Overwriting an item starts a new lifetime.
// Value is provider-specific: Memory stores it by reference, without copying.
type Item struct {
	Key       Key
	Value     any
	CreatedAt time.Time
	ExpiresAt time.Time     // Zero for NoExpiration.
	TTL       time.Duration // Resolved TTL at Set, not the remaining lifetime.
}

// Statistics describes one provider instance, across all namespaces. Counters
// are cumulative until Close, including across deletion. Entries counts live
// items; remote scans may observe them at different times. Only Get affects Hits/Misses; only absent/expired
// Get calls are misses. Other errors and listings are not hits or misses. Sets counts
// successful writes, Deletes counts live items explicitly removed, Expirations
// counts expired items reclaimed exactly once when ExpirationsTracked is true.
// Otherwise Expirations is zero (unknown, not proof of no expirations).
// Counters describe calls through this instance; Entries covers its storage
// scope, which remote instances may share. Live overwrites are only Sets.
type Statistics struct {
	Entries            uint64
	Hits               uint64
	Misses             uint64
	Sets               uint64
	Deletes            uint64
	Expirations        uint64
	ExpirationsTracked bool
}

// Provider is the public storage contract. All methods must be concurrency safe,
// including calls concurrent with Close. Empty key names return ErrInvalidKey;
// invalid TTLs return ErrInvalidExpiration. Get/Delete on absent or expired keys
// return ErrNotFound. Errors must support errors.Is. Failed Get/All/Namespaces/Stats return
// zero results. Validation/encoding failures must preserve the previous value.
// A transport failure can leave a remote write's outcome unknown.
//
// Items expired at the operation's snapshot time must never be returned,
// independently of background cleanup.
// All returns live snapshots in one exact namespace, sorted by name; empty
// results are non-nil. DeleteAll removes live items in that exact namespace and
// returns their count; no matches is (0, nil). The empty namespace is ordinary,
// never a wildcard. Namespaces returns sorted, distinct namespace names with
// live items, including ""; empty results are non-nil. Enumeration consistency
// and bulk atomicity are provider-specific; remote scans need not represent one
// point in time. DeleteAll may return a partial acknowledged count with an error;
// the last remote command's outcome may be unknown. Providers document this.
//
// Stats follows Statistics semantics. Close is idempotent, releases resources,
// waits for background workers, and makes all storage methods return ErrClosed
// (before validating arguments). Constructors start any workers and clean up on
// failure. The successful constructor's caller owns Close. There is no GC hook.
type Provider interface {
	Get(Key) (Item, error)
	Set(Key, any, time.Duration) error
	Delete(Key) error
	All(namespace string) ([]Item, error)
	DeleteAll(namespace string) (int, error)
	Namespaces() ([]string, error)
	Stats() (Statistics, error)
	Close() error
}

var providers registry.Registry[Provider]

// Register stores a factory without creating an instance. Pass nil for decode
// to accept only typed options. Registry errors retain their identity.
func Register[O any](name string, factory func(O) (Provider, error), decode func(map[string]any) (O, error)) error {
	return registry.Register(&providers, name, factory, decode)
}

// MustRegister is Register for provider init functions; it panics on error.
func MustRegister[O any](name string, factory func(O) (Provider, error), decode func(map[string]any) (O, error)) {
	registry.MustRegister(&providers, name, factory, decode)
}

// Providers returns a sorted snapshot of registered provider names.
func Providers() []string { return providers.Names() }

// New creates an independent provider client and owning Manager. Import the provider
// package to register it. Provider options are typed values or decoded maps;
// untyped nil is rejected. No instances are cached by name. Remote storage may
// be shared when clients use the same backend and application key prefix.
func New(name string, options any) (*Manager, error) {
	p, err := providers.Create(name, options)
	if err != nil {
		return nil, err
	}
	return NewManager(p)
}

type instance struct {
	provider   Provider
	defaultTTL atomic.Int64
	closeOnce  sync.Once
	closeErr   error
}

// Manager adds namespace views, default TTL resolution, and shared lifecycle to
// a Provider. Obtain it through New/NewManager; its zero value is not usable.
// All methods are concurrency safe. Do not copy a Manager; use Namespace.
type Manager struct {
	instance  *instance
	namespace string
}

// NewManager takes lifecycle ownership of a directly constructed provider.
// Do not wrap the same provider in multiple owning Managers. Nil and typed-nil
// providers are rejected. On success the caller must eventually call Close.
func NewManager(p Provider) (*Manager, error) {
	if p == nil {
		return nil, ErrInvalidProvider
	}
	v := reflect.ValueOf(p)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		if v.IsNil() {
			return nil, ErrInvalidProvider
		}
	}
	i := &instance{provider: p}
	i.defaultTTL.Store(int64(time.Hour))
	return &Manager{instance: i}, nil
}

// Namespace returns a borrowed view of the same instance in an exact namespace.
// Names are absolute, not nested: m.Namespace("a").Namespace("b") selects "b".
// The empty namespace selects the root. Views share the default TTL, statistics
// and lifecycle. The creating caller owns Close; consumers should borrow views.
func (m *Manager) Namespace(name string) *Manager {
	return &Manager{instance: m.instance, namespace: name}
}

// SetDefaultExpiration changes the shared default for future Set calls using
// DefaultExpiration. Existing items retain their TTL. Zero is invalid here.
func (m *Manager) SetDefaultExpiration(ttl time.Duration) error {
	if ttl != NoExpiration && ttl <= 0 {
		return ErrInvalidExpiration
	}
	m.instance.defaultTTL.Store(int64(ttl))
	return nil
}

// Get returns a live item in this namespace, or ErrNotFound.
func (m *Manager) Get(name string) (Item, error) {
	return m.instance.provider.Get(Key{Namespace: m.namespace, Name: name})
}

// Set inserts or replaces an item. DefaultExpiration uses the shared default;
// NoExpiration disables TTL; backend eviction/persistence is provider-specific.
// Other TTLs must be positive.
func (m *Manager) Set(name string, value any, ttl time.Duration) error {
	if ttl == DefaultExpiration {
		ttl = time.Duration(m.instance.defaultTTL.Load())
	}
	return m.instance.provider.Set(Key{Namespace: m.namespace, Name: name}, value, ttl)
}

// Delete removes a live item in this namespace, or returns ErrNotFound.
func (m *Manager) Delete(name string) error {
	return m.instance.provider.Delete(Key{Namespace: m.namespace, Name: name})
}

// All lists this namespace's live items, sorted by name. It does not count hits.
func (m *Manager) All() ([]Item, error) { return m.instance.provider.All(m.namespace) }

// Namespaces returns sorted distinct namespaces with live items in this
// provider's storage scope, regardless of the view's selected namespace.
func (m *Manager) Namespaces() ([]string, error) { return m.instance.provider.Namespaces() }

// DeleteAll removes this namespace's live items and returns their count.
// Other namespaces are untouched, including when this namespace is empty.
// Remote deletion may partially succeed: the count reports acknowledged live
// deletions even with an error; the last command's outcome may be unknown.
func (m *Manager) DeleteAll() (int, error) {
	return m.instance.provider.DeleteAll(m.namespace)
}

// Stats reports instance-wide statistics, including other namespace views.
func (m *Manager) Stats() (Statistics, error) { return m.instance.provider.Stats() }

// Close closes the entire shared instance, including all namespace views.
// It calls Provider.Close exactly once and returns the same result on every call.
// SetDefault and replacement of the default never call Close implicitly.
func (m *Manager) Close() error {
	m.instance.closeOnce.Do(func() { m.instance.closeErr = m.instance.provider.Close() })
	return m.instance.closeErr
}

var defaultInstance atomic.Pointer[Manager]

// SetDefault publishes an existing Manager. Nil clears it. This only shares a
// reference: it neither creates nor closes instances, nor transfers ownership.
func SetDefault(m *Manager) { defaultInstance.Store(m) }

// Default returns the exact published Manager, or ErrNoDefault. It never creates
// an instance. Closing the published Manager leaves a closed reference here;
// the owner should clear or replace it explicitly.
func Default() (*Manager, error) {
	m := defaultInstance.Load()
	if m == nil {
		return nil, ErrNoDefault
	}
	return m, nil
}

// PayloadBytes reports live value payload bytes when the provider can measure
// all values. It excludes keys, allocator overhead and storage capacity.
func (m *Manager) PayloadBytes() (uint64, bool) {
	p, ok := m.instance.provider.(interface{ PayloadBytes() (uint64, bool) })
	if !ok {
		return 0, false
	}
	return p.PayloadBytes()
}
