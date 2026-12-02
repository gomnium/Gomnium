// Package authentication adapts Auth sessions to the Gomnium Router guard.
package authentication

import (
	"context"
	"errors"
	"net/http"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/session"
	"github.com/gomnium/gomnium/router"
)

type contextKey struct{}
type state struct {
	principal auth.Principal
	err       error
	header    http.Header
}

// Adapter combines trusted inherited authentication middleware and a Router guard.
type Adapter struct {
	service  *auth.Service
	sessions session.Sessions
}

// New validates explicit Service and session dependencies.
func New(s *auth.Service, sessions session.Sessions) (*Adapter, error) {
	if s == nil || auth.Nil(sessions) {
		return nil, auth.ErrConfiguration
	}
	return &Adapter{s, sessions}, nil
}

// Middleware authenticates server-side sessions and installs typed state before
// Router's guard. Register globally using Router.Use; errors are retained for
// Secure routes, while Public login/callback routes remain reachable.
func (a *Adapter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		record, err := a.sessions.Read(r)
		var p auth.Principal
		if err == nil {
			p, err = a.service.Resume(r.Context(), record)
		}
		st := state{principal: p, err: err, header: w.Header()}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), contextKey{}, st)))
	})
}

// Check fails closed when middleware was omitted. Router maps infrastructure
// failures to its safe 500; invalid/disabled sessions become generic 401.
func (a *Adapter) Check(r *http.Request, _ router.Route) (router.Identity, error) {
	st, ok := r.Context().Value(contextKey{}).(state)
	if !ok {
		return router.Identity{}, router.ErrUnauthenticated
	}
	st.header.Set("Cache-Control", "no-store")
	st.header.Set("Referrer-Policy", "no-referrer")
	if st.err != nil {
		for _, denied := range []error{auth.ErrCredentials, auth.ErrUnknownIdentity, auth.ErrDisabled, auth.ErrExpired, auth.ErrToken, auth.ErrState} {
			if errors.Is(st.err, denied) {
				return router.Identity{}, router.ErrUnauthenticated
			}
		}
		return router.Identity{}, auth.ErrUnavailable
	}
	if !st.principal.Valid() {
		return router.Identity{}, router.ErrUnauthenticated
	}
	return router.Identity{Subject: st.principal.User().ID}, nil
}

// From retrieves an authenticated principal from trusted adapter middleware.
func From(r *http.Request) (auth.Principal, bool) {
	st, ok := r.Context().Value(contextKey{}).(state)
	return st.principal, ok && st.err == nil && st.principal.Valid()
}
