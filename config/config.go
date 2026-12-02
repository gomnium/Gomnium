// Package config defines an extensible configuration provider contract and a
// registry of typed factories. Import a provider package to activate it.
package config

import (
	"reflect"
	"strings"

	"github.com/gomnium/gomnium/registry"
)

// Provider loads configuration into a non-nil pointer to a struct. Invalid
// destination shapes return ErrInvalidType before source I/O. Load must decode
// into a fresh candidate and assign only on success; failure leaves destination
// unchanged. Successful loads do not carry stale destination fields forward.
//
// Calls with distinct destinations must be concurrency safe, with independent
// mutable results. Callers synchronize access to the same destination. Providers
// document their own options, formats, tags, conversions, source precedence and
// resource ownership. Errors support errors.Is; diagnostics must omit secrets.
// Registration stores factories only. Importing a provider must not read sources,
// open connections or start workers. Config does not own a shared default value.
type Provider interface {
	Load(destination any) error
}

var providers registry.Registry[Provider]

// Register stores a typed provider factory and an optional dynamic options decoder.
// It creates no instance. Names and errors follow Registry's existing contract.
func Register[O any](name string, factory func(O) (Provider, error), decode func(map[string]any) (O, error)) error {
	return registry.Register(&providers, name, factory, decode)
}

// MustRegister is Register for initialization-time registration; it panics on error.
func MustRegister[O any](name string, factory func(O) (Provider, error), decode func(map[string]any) (O, error)) {
	registry.MustRegister(&providers, name, factory, decode)
}

// Providers returns sorted canonical names of registered provider factories.
func Providers() []string { return providers.Names() }

// New creates an independent provider from typed or dynamically decoded options.
// Import the provider package first. New never caches live instances. Factories
// must clean up partial construction and return a usable, non-nil provider.
func New(name string, options any) (Provider, error) {
	p, err := providers.Create(name, options)
	if err != nil {
		return nil, err
	}
	if nilProvider(p) {
		return nil, ErrInvalidProvider
	}
	return p, nil
}

// Load returns a freshly loaded struct T and optionally validates it. This typed
// convenience works with registered or directly constructed third-party providers.
// Failure returns zero T, even if a broken provider partially changes its temporary
// destination. Provider errors retain their identity. Arbitrary validator messages
// are redacted; Invalid supplies a safe Go field path (independent of provider tags).
// A Validate method is never invoked automatically; pass it as the callback to opt in.
// Assign/publish the result only after success; the application owns synchronization.
func Load[T any](p Provider, validate func(T) error) (T, error) {
	var zero T
	t := reflect.TypeFor[T]()
	if t.Kind() != reflect.Struct {
		return zero, failure(ErrInvalidType, "type", "")
	}
	if nilProvider(p) {
		return zero, ErrInvalidProvider
	}
	var candidate T
	if err := p.Load(&candidate); err != nil {
		return zero, err
	}
	if validate != nil {
		if err := validationError(t, validate(candidate)); err != nil {
			return zero, err
		}
	}
	return candidate, nil
}

func nilProvider(p Provider) bool {
	if p == nil {
		return true
	}
	v := reflect.ValueOf(p)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	}
	return false
}

// Validation uses exported Go field names, so core policy depends on no provider's
// tags or decoder. Stop at a collection parent rather than disclose dynamic keys.
func validationField(t reflect.Type, path string) string {
	var fields []string
	for _, name := range strings.Split(path, ".") {
		seen := make(map[reflect.Type]bool)
		for t.Kind() == reflect.Pointer {
			if seen[t] {
				return strings.Join(fields, ".")
			}
			seen[t] = true
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct {
			break
		}
		f, ok := t.FieldByName(name)
		if !ok || f.PkgPath != "" {
			break
		}
		fields = append(fields, name)
		t = f.Type
	}
	return strings.Join(fields, ".")
}
