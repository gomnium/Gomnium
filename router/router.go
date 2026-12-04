// Package router builds immutable HTTP routing tables with inherited middleware,
// route metadata and fail-closed security, using registered matching providers.
package router

import (
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"sync"

	"github.com/gomnium/gomnium/registry"
)

var (
	ErrInvalidProvider = errors.New("router: nil provider or compiled handler")
	ErrInvalidRoute    = errors.New("router: invalid route configuration")
	ErrConflict        = errors.New("router: conflicting routes")
	ErrFinalized       = errors.New("router: configuration frozen during or after finalization")
	ErrSecurity        = errors.New("router: invalid security configuration")
	ErrNotFound        = errors.New("router: route not found")
)

// Definition is a flattened method/path/handler registration. Providers must not
// mutate or retain the input slice. Handler already enforces Gomnium policies.
type Definition struct {
	// MultiMethod delegates method selection to a framework operation dispatcher.
	MultiMethod bool
	Method      string
	Pattern     string
	Handler     http.Handler
}

// Provider compiles definitions atomically into a fresh concurrent HTTP handler.
// Compile must preserve method, wildcard, HEAD, redirect and 405/Allow semantics
// documented by Router, populate Request.PathValue, and return configuration
// errors without publishing partial handlers. A nil notFound selects native 404;
// a nonnil handler customizes only unmatched paths, never method mismatches.
// No servers, goroutines or resources are started.
// Providers do not implement grouping, middleware, metadata or authentication.
type Provider interface {
	Compile(routes []Definition, notFound http.Handler) (http.Handler, error)
}

var providers registry.Registry[Provider]

// Register stores a typed factory and optional map decoder. Imports register
// factories only. Names and error identity follow Registry.
func Register[O any](name string, factory func(O) (Provider, error), decode func(map[string]any) (O, error)) error {
	return registry.Register(&providers, name, factory, decode)
}

// MustRegister panics on invalid initialization-time registration.
func MustRegister[O any](name string, factory func(O) (Provider, error), decode func(map[string]any) (O, error)) {
	registry.MustRegister(&providers, name, factory, decode)
}

// Providers returns sorted canonical registered names, as an owned snapshot.
func Providers() []string { return providers.Names() }

// Router owns configuration and compilation. Construct it with New; do not copy
// it. Configuration, inspection and Finalize are safe concurrently. Application
// handlers, middleware, guards and filesystems must themselves be safe to share.
// There is no default router, listener or lifecycle resource owned by Router.
type Router struct {
	applicationProvider string // Active during synchronous application registration.
	root                *Group
	matched             []Middleware
	mu                  sync.Mutex
	provider            Provider
	routes              []registration
	names               map[string]int
	patterns            map[string]int
	guard               Guard
	notFound            http.Handler
	spa                 *spaFallback
	errorHandler        ErrorHandler
	attempt             *compilation
	handler             http.Handler
}

type compilation struct {
	done    chan struct{}
	handler http.Handler
	err     error
}

type registration struct {
	info       Route
	handler    http.Handler
	middleware []Middleware
	inherited  []Middleware
	group      *Group
}

// New constructs an independent configurable router through Registry. Import the
// provider first and pass its typed options. Nil/typed-nil results are rejected.
func New(name string, options any) (*Router, error) {
	p, err := providers.Create(name, options)
	if err != nil {
		return nil, err
	}
	if isNil(p) {
		return nil, ErrInvalidProvider
	}
	r := &Router{provider: p, names: map[string]int{}, patterns: map[string]int{}, errorHandler: defaultError}
	r.root = &Group{router: r, access: Public}
	return r, nil
}

func isNil(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return rv.IsNil()
	}
	return false
}

// UseMatched installs middleware on every registered route after matching and
// before group middleware and the security guard. RouteInfo is available.
// Unmatched routes, redirects and SPA fallbacks retain their existing handling.
func (r *Router) UseMatched(middlewares ...Middleware) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.frozen() {
		return ErrFinalized
	}
	for _, mw := range middlewares {
		if mw == nil {
			return ErrInvalidRoute
		}
	}
	r.matched = append(r.matched, middlewares...)
	return nil
}

func (r *Router) frozen() bool { return r.attempt != nil || r.handler != nil }

// SetGuard configures the shared authentication/authorization boundary. A guard
// sees route metadata and the original request method. Nil guards are rejected.
func (r *Router) SetGuard(g Guard) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.frozen() {
		return ErrFinalized
	}
	if isNil(g) {
		return ErrSecurity
	}
	r.guard = g
	return nil
}

// SetNotFound customizes unmatched paths; native 405 and Allow are preserved.
func (r *Router) SetNotFound(h http.Handler) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.frozen() {
		return ErrFinalized
	}
	if isNil(h) {
		return ErrInvalidRoute
	}
	r.notFound = h
	return nil
}

// SetErrorHandler customizes security errors. It receives only a safe status,
// never credentials or guard error text. Configure before Finalize.
func (r *Router) SetErrorHandler(h ErrorHandler) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.frozen() {
		return ErrFinalized
	}
	if h == nil {
		return ErrInvalidRoute
	}
	r.errorHandler = h
	return nil
}

// Finalize freezes successful configuration and returns the same handler on
// subsequent calls. Concurrent callers share the in-flight compilation result.
// Failed compilation publishes nothing and permits corrected configuration and
// retry. Registration during compilation returns ErrFinalized. Middleware is
// constructed once outside the configuration lock; application panics propagate.
// Global Use middleware also wraps unmatched paths, redirects and 405 responses.
func (r *Router) Finalize() (http.Handler, error) {
	r.mu.Lock()
	if r.handler != nil {
		h := r.handler
		r.mu.Unlock()
		return h, nil
	}
	if a := r.attempt; a != nil {
		r.mu.Unlock()
		<-a.done
		return a.handler, a.err
	}
	a := &compilation{done: make(chan struct{})}
	r.attempt = a
	specs := make([]registration, len(r.routes))
	for i, s := range r.routes {
		specs[i] = s
		// Root middleware wraps the complete provider; other scopes wrap matches.
		var ancestry []*Group
		for g := s.group; g.parent != nil; g = g.parent {
			ancestry = append(ancestry, g)
		}
		specs[i].inherited = append([]Middleware(nil), r.matched...)
		for j := len(ancestry) - 1; j >= 0; j-- {
			specs[i].inherited = append(specs[i].inherited, ancestry[j].middleware...)
		}
	}
	guard, nf, onError := r.guard, r.notFound, r.errorHandler
	spa := r.spa
	global := append([]Middleware(nil), r.root.middleware...)
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if a.handler == nil && a.err == nil {
			a.err = fmt.Errorf("%w: compilation interrupted", ErrInvalidRoute)
		}
		if a.err == nil {
			r.handler = a.handler
		}
		r.attempt = nil
		close(a.done)
	}()
	preflight := false
	defs := make([]Definition, 0, len(specs))
	wildcards := map[string]*operationRoutes{}
	for _, s := range specs {
		if s.info.Access == Secure && isNil(guard) {
			a.err = fmt.Errorf("%w: Secure route requires guard", ErrSecurity)
			return nil, a.err
		}
		// Route middleware sits inside security; inherited middleware sits outside.
		routeMW := s.middleware
		h, err := chain(s.handler, routeMW, nil)
		if err != nil {
			a.err = err
			return nil, err
		}
		if s.info.Access == Secure {
			h = protect(h, guard, s.info, onError)
		}
		h = preflightTerminal(h, &preflight)
		h, err = chain(h, s.inherited, &preflight)
		if err != nil {
			a.err = err
			return nil, err
		}
		h = withRoutePolicy(h, s.info, &preflight)
		if s.info.Wildcard == "" {
			defs = append(defs, Definition{Method: s.info.Method, Pattern: s.info.Pattern, Handler: h})
			continue
		}
		ops := wildcards[s.info.Wildcard]
		if ops == nil {
			ops = &operationRoutes{pattern: s.info.Wildcard, handlers: map[string]map[string]http.Handler{}}
			wildcards[s.info.Wildcard] = ops
			defs = append(defs, Definition{MultiMethod: true, Pattern: s.info.Wildcard, Handler: ops})
		}
		if err := ops.add(s.info.Operation, s.info.Method, h); err != nil {
			a.err = err
			return nil, err
		}
	}
	for pattern := range wildcards {
		for _, def := range defs {
			if def.MultiMethod && def.Pattern == pattern {
				continue
			}
			overlap, err := pathsOverlap(pattern, def.Pattern)
			if err != nil {
				a.err = err
				return nil, err
			}
			if overlap {
				a.err = fmt.Errorf("%w: wildcard %s overlaps %s", ErrConflict, pattern, def.Pattern)
				return nil, a.err
			}
		}
	}
	if spa != nil {
		nf = spa.handler(nf)
	}
	var native http.Handler
	dispatch := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if preflight {
			dispatchPreflight(native, w, req)
		} else {
			native.ServeHTTP(w, req)
		}
	})
	h, err := chain(dispatch, global, &preflight)
	if err == nil {
		if preflight {
			nf = preflightNotFound(nf)
		}
		native, err = r.provider.Compile(defs, nf)
		if err == nil && isNil(native) {
			err = ErrInvalidProvider
		}
	}
	if err != nil {
		a.err = err
		return nil, err
	}
	if preflight {
		h = preparePreflight(h)
	} else if len(global) == 0 {
		h = native
	}

	a.handler = h
	return h, nil
}
