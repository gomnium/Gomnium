// Package registry provides scoped, concurrent registries of named provider
// factories. Each registry serves one provider type; each registration declares
// its own option type. Provider names are case-insensitive ASCII identifiers,
// stored in lowercase. Registry does not store provider instances.
package registry

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
)

var (
	// ErrInvalidName indicates a name outside [A-Za-z0-9][A-Za-z0-9._-]*.
	ErrInvalidName = errors.New("registry: invalid provider name")
	// ErrInvalidFactory indicates a nil constructor function.
	ErrInvalidFactory = errors.New("registry: nil provider factory")
	// ErrDuplicate indicates that a name is already registered, ignoring ASCII case.
	ErrDuplicate = errors.New("registry: provider already registered")
	// ErrNotFound indicates that a valid name has not been registered.
	ErrNotFound = errors.New("registry: provider not found")
	// ErrInvalidOptions indicates an option type mismatch or a decoding failure.
	ErrInvalidOptions = errors.New("registry: invalid provider options")
)

// Registry stores factories returning P, normally a module's provider interface.
// Its zero value is ready for use. A Registry must not be copied after first use.
// All operations are safe to call concurrently. Factories and decoders execute
// outside the registry lock and must themselves support concurrent calls.
type Registry[P any] struct {
	mu        sync.RWMutex
	factories map[string]func(any) (P, error)
}

// New returns an empty, independent registry for providers of type P.
func New[P any]() *Registry[P] {
	return &Registry[P]{}
}

// Register adds a named factory to r without invoking it. Names are case-insensitive
// and must match [A-Za-z0-9][A-Za-z0-9._-]*. Names are stored in ASCII lowercase;
// whitespace is never trimmed. Existing registrations cannot be replaced, including
// by a name differing only in case. A nil factory returns ErrInvalidFactory;
// incompatible function signatures are rejected by the Go compiler.
//
// The factory accepts provider-specific options O and returns P and an error.
// If Create receives options assignable to O, they go directly to the factory.
// Otherwise, a map[string]any may be converted to O by decode. Pass nil to disable
// decoding. Validation common to both paths belongs in the factory.
//
// Register is a function because Go methods cannot declare an additional type
// parameter O. The registry pointer r must be non-nil.
func Register[P, O any](r *Registry[P], name string, factory func(O) (P, error), decode func(map[string]any) (O, error)) error {
	if err := checkName(name); err != nil {
		return err
	}
	if factory == nil {
		return fmt.Errorf("%w: %q", ErrInvalidFactory, name)
	}
	canonical := strings.ToLower(name) // Validation above restricts names to ASCII.

	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.factories[canonical]; exists {
		return fmt.Errorf("%w: %q", ErrDuplicate, name)
	}
	if r.factories == nil {
		r.factories = make(map[string]func(any) (P, error))
	}
	r.factories[canonical] = func(raw any) (P, error) {
		options, ok := raw.(O)
		if !ok {
			var zero P
			data, isMap := raw.(map[string]any)
			if !isMap || decode == nil {
				return zero, fmt.Errorf("%w: unexpected type %T", ErrInvalidOptions, raw)
			}
			var err error
			options, err = decode(data)
			if err != nil {
				return zero, fmt.Errorf("%w: decode: %w", ErrInvalidOptions, err)
			}
		}
		return factory(options)
	}
	return nil
}

// MustRegister calls Register and panics with its error on failure. It is intended
// for initialization-time registration in provider packages. Provider names are
// case-insensitive, as with Register.
func MustRegister[P, O any](r *Registry[P], name string, factory func(O) (P, error), decode func(map[string]any) (O, error)) {
	if err := Register(r, name, factory, decode); err != nil {
		panic(err)
	}
}

// Create invokes the named factory with typed options or a dynamically decoded
// map. Provider lookup is case-insensitive; option values are passed unchanged.
// Every call invokes the factory; instances are never cached. Untyped nil
// options are rejected. Use the provider's zero options value for defaults, or
// a typed nil if its declared option type permits nil.
//
// Create returns the zero value of P on any error. Decoder and constructor errors
// are wrapped with the provider name and remain available through errors.Is and
// errors.As. Registry does not recover panics from provider code or manage the
// lifetime of returned providers. A successful factory must return a usable P.
func (r *Registry[P]) Create(name string, options any) (P, error) {
	var zero P
	if err := checkName(name); err != nil {
		return zero, err
	}
	canonical := strings.ToLower(name)
	r.mu.RLock()
	factory, exists := r.factories[canonical]
	r.mu.RUnlock()
	if !exists {
		return zero, fmt.Errorf("%w: %q", ErrNotFound, name)
	}
	provider, err := factory(options)
	if err != nil {
		return zero, fmt.Errorf("registry: create %q: %w", name, err)
	}
	return provider, nil
}

// Has reports whether name is registered, ignoring ASCII case. Invalid names
// return false; whitespace is never trimmed.
func (r *Registry[P]) Has(name string) bool {
	if checkName(name) != nil {
		return false
	}
	canonical := strings.ToLower(name)
	r.mu.RLock()
	_, exists := r.factories[canonical]
	r.mu.RUnlock()
	return exists
}

// Names returns a sorted, independent snapshot of lowercase canonical provider
// names. An empty registry returns an empty, non-nil slice.
func (r *Registry[P]) Names() []string {
	r.mu.RLock()
	names := make([]string, 0, len(r.factories))
	for name := range r.factories {
		names = append(names, name)
	}
	r.mu.RUnlock()
	slices.Sort(names)
	return names
}

func checkName(name string) error {
	if name == "" {
		return fmt.Errorf("%w: name is empty", ErrInvalidName)
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		alphanumeric := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
		if !alphanumeric && (i == 0 || c != '.' && c != '_' && c != '-') {
			return fmt.Errorf("%w: %q", ErrInvalidName, name)
		}
	}
	return nil
}
