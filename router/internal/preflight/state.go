// Package preflight coordinates route-aware preflights between Router and its
// optional CORS middleware. This is private middleware plumbing, not a provider
// contract or an authentication mechanism.
package preflight

import (
	"context"
	"net/http"
	"sync/atomic"
)

// Capability opts a middleware's returned handler into preflight dispatch.
// It is discovered while compiling global/inherited middleware, never per request.
type Capability interface {
	http.Handler
	PreflightEnabled() bool
}

type key struct{}

// State is unique to one genuine preflight. Approval is CORS policy only;
// completion means all inherited middleware reached Router's terminal boundary.
type State struct {
	Method    string
	allowed   atomic.Bool
	completed atomic.Bool
}

// Prepare installs private state without changing the caller's request.
func Prepare(r *http.Request) *http.Request {
	if r.Method == http.MethodOptions && r.Header.Get("Origin") != "" && r.Header.Get("Access-Control-Request-Method") != "" {
		return r.WithContext(context.WithValue(r.Context(), key{}, &State{Method: r.Header.Get("Access-Control-Request-Method")}))
	}
	return r
}

// Of retrieves state only inside an opted-in Router preflight dispatch.
func Of(r *http.Request) *State { state, _ := r.Context().Value(key{}).(*State); return state }

// Allow records a trusted policy's approval without creating an identity.
func (s *State) Allow() { s.allowed.Store(true) }

// Allowed reports whether at least one CORS policy approved the request.
func (s *State) Allowed() bool { return s.allowed.Load() }

// Complete is called only by the matched terminal, before guards/applications.
func (s *State) Complete() { s.completed.Store(true) }

// Completed excludes premature short circuits, misses, method errors and redirects.
func (s *State) Completed() bool { return s.completed.Load() }
