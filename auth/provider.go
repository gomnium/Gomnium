package auth

import (
	"context"
	"net/url"
	"reflect"
	"strings"
	"time"

	"github.com/gomnium/gomnium/registry"
)

// Provider identifies the mechanism namespace. Implement CredentialProvider or
// BrowserProvider as appropriate. Instances must be safe for concurrent use.
// Optional io.Closer remains application-owned; imports only register factories.
type Provider interface{ Name() string }

// Credentials is a bounded submitted password credential. Never log it.
type Credentials struct{ Identifier, Password string }

// CredentialProvider verifies submitted credentials without owning HTTP or sessions.
type CredentialProvider interface {
	Provider
	Verify(context.Context, Credentials) (Claims, error)
}

// Transaction secrets must stay server-side. Binding identifies the initiating
// browser session; it is never accepted from a query parameter.
type Transaction struct {
	State, Verifier, Nonce, Binding string
	Expires                         time.Time
	Provider                        string
	LinkUser                        string
	LinkSession                     SessionRecord // Original authorizing session, checked again at callback.
}

// BrowserProvider exchanges browser authorization evidence; Service owns state.
type BrowserProvider interface {
	Provider
	FlowID() string
	AuthorizationURL(Transaction) string
	Exchange(context.Context, Transaction, url.Values) (Claims, error)
}

var providers registry.Registry[Provider]

// Register adds a typed factory and optional dynamic decoder, without construction.
func Register[O any](name string, factory func(O) (Provider, error), decode func(map[string]any) (O, error)) error {
	return registry.Register(&providers, name, factory, decode)
}

// MustRegister panics on invalid initialization-time registration.
func MustRegister[O any](name string, factory func(O) (Provider, error), decode func(map[string]any) (O, error)) {
	registry.MustRegister(&providers, name, factory, decode)
}

// Providers returns a sorted canonical snapshot of registered factory names.
func Providers() []string { return providers.Names() }

// New constructs an independent provider and rejects nil or mismatched factories.
func New(name string, options any) (Provider, error) {
	p, err := providers.Create(name, options)
	if err != nil {
		return nil, err
	}
	if Nil(p) || p.Name() != strings.ToLower(name) {
		return nil, ErrInvalidProvider
	}
	return p, nil
}

// Nil detects nil and typed-nil injected capabilities without unsafe conversions.
func Nil(v any) bool {
	if v == nil {
		return true
	}
	r := reflect.ValueOf(v)
	switch r.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Func, reflect.Map, reflect.Slice, reflect.Chan:
		return r.IsNil()
	}
	return false
}
