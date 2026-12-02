// Package module is a test fixture demonstrating module-owned registration.
package module

import "github.com/gomnium/gomnium/registry"

// Provider is the fixture's provider contract.
type Provider interface {
	Message() string
}

var providers registry.Registry[Provider]

// Register adds a factory with provider-specific options.
func Register[O any](name string, factory func(O) (Provider, error), decode func(map[string]any) (O, error)) error {
	return registry.Register(&providers, name, factory, decode)
}

// MustRegister adds an initialization-time factory or panics.
func MustRegister[O any](name string, factory func(O) (Provider, error), decode func(map[string]any) (O, error)) {
	registry.MustRegister(&providers, name, factory, decode)
}

// New creates a provider from this module's registry.
func New(name string, options any) (Provider, error) {
	return providers.Create(name, options)
}
