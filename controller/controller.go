// Package controller adapts explicitly registered, typed application actions to
// net/http. Controllers hold shared dependencies; Context holds request state.
// Imports perform no registration, I/O, construction or background work.
package controller

import (
	"errors"
	"fmt"
	"net/http"
	"reflect"

	"github.com/gomnium/gomnium/locale"
)

var (
	ErrConfiguration     = errors.New("controller: invalid configuration")
	ErrCommitted         = errors.New("controller: response already completed or committed")
	ErrLocaleUnavailable = errors.New("controller: locale not configured")
	ErrMissingResponse   = errors.New("controller: action returned nil without committing a response")
	ErrFinalized         = errors.New("controller: bindings are finalizing or finalized")
)

// Func is a compile-time checked action. A bound method may capture a shared
// Controller; its receiver and dependencies must support concurrent requests.
// A nil receiver hidden inside a nonnil bound method cannot be detected.
type Func func(*Context) error

// Options configures an immutable Adapter. Zero values select JSON, a 1 MiB
// request limit, permissive JSON fields and safe JSON errors. Dependencies remain
// application-owned and must be concurrency-safe. No Accept negotiation changes
// the selected renderer. Language defaults to NegotiateLanguage when Locale is set.
type Options struct {
	Renderer            Renderer
	MaxBodyBytes        int64
	RejectUnknownFields bool
	// StrictResponse treats successful actions without committed output as errors.
	// Default false preserves native empty-200 behavior.
	StrictResponse bool
	Validator      Validator
	Locale         *locale.Translator
	Language       LanguageSelector
	ErrorHandler   ErrorHandler
	// OnError observes original errors, including errors after commitment. It must
	// protect secrets if logging; no logger or recovery mechanism is installed.
	OnError    func(*http.Request, error)
	Descriptor *Descriptor
	ActionID   string
}

// Option applies an explicit action or Controller-scope configuration override.
type Option func(*Options) error

// WithRenderer overrides the inherited renderer. Nil/typed-nil values fail.
func WithRenderer(r Renderer) Option {
	return func(o *Options) error {
		if nilValue(r) {
			return invalid("nil Renderer")
		}
		o.Renderer = r
		return nil
	}
}

// WithMetadata attaches authored identities. It never grants access, registers a
// route, synchronizes Locale or exposes metadata through an HTTP endpoint.
// Once an identity is selected, a conflicting override is rejected. This option
// attaches request metadata only; use Bindings for validated route association.
func WithMetadata(d *Descriptor, actionID string) Option {
	return func(o *Options) error {
		if o.Descriptor != nil && (o.Descriptor != d || o.ActionID != actionID) {
			return invalid("conflicting action metadata")
		}
		o.Descriptor, o.ActionID = d, actionID
		return nil
	}
}

// Adapter holds reusable explicit configuration, without owning dependencies.
// Use New for an application default, then With for optional Controller defaults.
type Adapter struct{ options Options }

// New validates and snapshots configuration. It performs no I/O.
func New(o Options) (*Adapter, error) {
	if o.Renderer == nil {
		o.Renderer = JSONRenderer{}
	}
	if nilValue(o.Renderer) {
		return nil, invalid("nil Renderer")
	}
	if o.MaxBodyBytes < 0 {
		return nil, invalid("negative MaxBodyBytes")
	}
	if o.MaxBodyBytes == 0 {
		o.MaxBodyBytes = 1 << 20
	}
	if o.Locale != nil && o.Locale.Snapshot() == nil || o.Locale == nil && o.Language != nil {
		return nil, invalid("Locale and Language configuration")
	}
	if o.Locale != nil && o.Language == nil {
		o.Language = NegotiateLanguage
	}
	if (o.Descriptor == nil) != (o.ActionID == "") {
		return nil, invalid("Descriptor and ActionID must be supplied together")
	}
	if o.Descriptor != nil {
		if _, ok := o.Descriptor.Action(o.ActionID); !ok {
			return nil, invalid("unknown ActionID")
		}
	}
	if o.ErrorHandler == nil {
		o.ErrorHandler = defaultErrorHandler
	}
	return &Adapter{options: o}, nil
}

// With returns an independent configuration scope, for example one Controller's
// renderer. It does not bind a Controller instance or register any actions.
func (a *Adapter) With(options ...Option) (*Adapter, error) {
	if a == nil {
		return nil, invalid("nil Adapter")
	}
	o := a.options
	for _, option := range options {
		if option == nil {
			return nil, invalid("nil Option")
		}
		descriptor, actionID := o.Descriptor, o.ActionID
		if err := option(&o); err != nil {
			return nil, err
		}
		if descriptor != nil && (o.Descriptor != descriptor || o.ActionID != actionID) {
			return nil, invalid("conflicting action metadata")
		}
	}
	return New(o)
}

// Handler is Action with diagnostic configuration errors. No action runs until
// the returned handler is served. A fresh Context is allocated for every call.
// With StrictResponse disabled, nil without output leaves native HTTP's empty
// 200. StrictResponse reports ErrMissingResponse through the safe error policy
// unless final headers, streaming output, a flush or hijacking committed output.
func (a *Adapter) Handler(fn Func, options ...Option) (http.HandlerFunc, error) {
	if fn == nil {
		return nil, invalid("nil action")
	}
	scoped, err := a.With(options...)
	if err != nil {
		return nil, err
	}
	return func(w http.ResponseWriter, r *http.Request) {
		c := newContext(w, r, scoped.options)
		if r.Context().Err() != nil {
			return
		}
		if err := c.selectLanguage(); err != nil {
			c.handleError(err)
			return
		}
		err := fn(c)
		if err == nil && scoped.options.StrictResponse && !c.committed && r.Context().Err() == nil {
			err = ErrMissingResponse
		}
		c.handleError(err)
	}, nil
}

// MustAction constructs a handler or panics with the original construction error.
// Use only during application setup, before serving requests. Handler is the
// checked alternative. The returned handler introduces no request-time panic.
func (a *Adapter) MustAction(fn Func, options ...Option) http.HandlerFunc {
	h, err := a.Handler(fn, options...)
	if err != nil {
		panic(err)
	}
	return h
}

// Action is the initialization-time convenience alias for MustAction. It retains
// direct Router registration syntax and panics on invalid construction instead
// of losing the cause. Use Handler for checked setup, MustAction for explicit
// fail-fast intent. Construct handlers before serving requests.
func (a *Adapter) Action(fn Func, options ...Option) http.HandlerFunc {
	return a.MustAction(fn, options...)
}

// Handler adapts an action with default configuration and reports invalid options.
func Handler(fn Func, options ...Option) (http.HandlerFunc, error) {
	return (&Adapter{}).Handler(fn, options...)
}

// MustAction constructs a handler or panics with the original configuration error
// during application setup. Handler is the checked alternative.
func MustAction(fn Func, options ...Option) http.HandlerFunc {
	return (&Adapter{}).MustAction(fn, options...)
}

// Action is the initialization-time convenience alias for MustAction:
// r.GET("/items", Action(items.List)). Invalid construction panics immediately
// with its cause; it never returns a silent nil or a runtime error handler.
// Use Handler for checked setup, or MustAction to emphasize fail-fast intent.
func Action(fn Func, options ...Option) http.HandlerFunc {
	return MustAction(fn, options...)
}

func nilValue(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Func, reflect.Map, reflect.Slice, reflect.Chan:
		return rv.IsNil()
	}
	return false
}

func invalid(field string) error { return fmt.Errorf("%w: %s", ErrConfiguration, field) }
