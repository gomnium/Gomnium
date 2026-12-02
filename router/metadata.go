package router

import (
	"context"
	"net/http"
	"slices"
	"sync/atomic"

	"github.com/gomnium/gomnium/router/internal/preflight"
)

// AccessPolicy classifies routes. Inherit is valid only in configuration; all
// inspected and matched routes have the resolved Public or Secure policy.
type AccessPolicy uint8

const (
	Inherit AccessPolicy = iota
	Public
	Secure
)

// Route is an owned metadata snapshot, without handlers, identities or secrets.
// Pattern is the complete path (without method), retaining subtree semantics.
// Group is the complete group prefix. Version is inherited, optionally replaced.
type Route struct {
	Method      string
	Pattern     string
	Name        string
	Description string
	Access      AccessPolicy
	Group       string
	Version     string
	Tags        []string
}

func cloneRoute(r Route) Route { r.Tags = slices.Clone(r.Tags); return r }

// Routes returns registration-order copies, before or after finalization.
func (r *Router) Routes() []Route {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Route, len(r.routes))
	for i, s := range r.routes {
		out[i] = cloneRoute(s.info)
	}
	return out
}

// RouteByName looks up an explicit, case-sensitive fully prefixed name.
func (r *Router) RouteByName(name string) (Route, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i, ok := r.names[name]; ok {
		return cloneRoute(r.routes[i].info), nil
	}
	return Route{}, ErrNotFound
}

// RouteByPattern looks up the exact registered method and complete pattern;
// it does not perform HTTP matching or interpret GET as HEAD for inspection.
func (r *Router) RouteByPattern(method, pattern string) (Route, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i, ok := r.patterns[method+" "+pattern]; ok {
		return cloneRoute(r.routes[i].info), nil
	}
	return Route{}, ErrNotFound
}

type routeKey struct{}
type identityKey struct{}
type routeLogKey struct{}

// Logging alone may observe the matched route after downstream context cloning.
// This collector is request-local, holds immutable metadata and is allocated
// only by RequestLog outside matching. First match wins across nested routers.
// Atomic publication also permits safe logging around concurrent downstream work.
type routeLogState struct{ route atomic.Pointer[Route] }

func withRoute(h http.Handler, info Route) http.Handler { return withRoutePolicy(h, info, nil) }

func withRoutePolicy(h http.Handler, info Route, preflightEnabled *bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if preflightEnabled != nil && *preflightEnabled && preflight.Of(r) != nil {
			clone := r.WithContext(r.Context())
			clone.Method = http.MethodOptions
			r = clone
		}
		if state, ok := r.Context().Value(routeLogKey{}).(*routeLogState); ok {
			state.route.CompareAndSwap(nil, &info)
		}
		h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), routeKey{}, &info)))
	})
}

// RouteInfo returns a matched metadata copy. It is available to group and route
// middleware, guards and handlers. Global middleware runs outside matching.
func RouteInfo(r *http.Request) (Route, bool) {
	info, ok := r.Context().Value(routeKey{}).(*Route)
	if !ok {
		return Route{}, false
	}
	return cloneRoute(*info), true
}

// RouteName returns the matched route's name, or empty if unmatched/unnamed.
func RouteName(r *http.Request) string {
	info, _ := r.Context().Value(routeKey{}).(*Route)
	if info == nil {
		return ""
	}
	return info.Name
}

// RoutePattern returns the matched full path pattern, or empty if unmatched.
func RoutePattern(r *http.Request) string {
	info, _ := r.Context().Value(routeKey{}).(*Route)
	if info == nil {
		return ""
	}
	return info.Pattern
}

// IsSecure reports the matched route's resolved policy.
func IsSecure(r *http.Request) bool {
	info, _ := r.Context().Value(routeKey{}).(*Route)
	return info != nil && info.Access == Secure
}
