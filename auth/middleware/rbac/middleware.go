// Package rbac adapts permission checks to Secure Gomnium Router routes. Use
// Require/RequireAll/RequireAny in RouteOptions.Middleware, after the guard.
package rbac

import (
	"errors"
	"net/http"
	"slices"

	"github.com/gomnium/gomnium/auth/middleware/authentication"
	policy "github.com/gomnium/gomnium/auth/rbac"
	"github.com/gomnium/gomnium/router"
)

// Adapter holds an explicitly injected Authorizer and has no global state.
type Adapter struct{ authorizer *policy.Authorizer }

func New(a *policy.Authorizer) (*Adapter, error) {
	if a == nil {
		return nil, policy.ErrConfiguration
	}
	return &Adapter{a}, nil
}
func (a *Adapter) Require(key string) router.Middleware        { return a.require(policy.All, []string{key}) }
func (a *Adapter) RequireAll(keys ...string) router.Middleware { return a.require(policy.All, keys) }
func (a *Adapter) RequireAny(keys ...string) router.Middleware { return a.require(policy.Any, keys) }
func (a *Adapter) require(match policy.Match, keys []string) router.Middleware {
	keys = slices.Clone(keys)
	invalid := policy.ValidateRequest(match, keys) != nil || len(keys) == 0
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Referrer-Policy", "no-referrer")
			deny := func(code int) { http.Error(w, http.StatusText(code), code) }
			p, ok := authentication.From(r)
			if !ok {
				deny(http.StatusUnauthorized)
				return
			}
			// A trusted principal alone is insufficient: require matched Secure policy
			// AND proof its guard ran successfully for this same account. Group/global
			// middleware runs too early, and a Public route cannot become privileged.
			id, guarded := router.IdentityFrom(r)
			if !router.IsSecure(r) || !guarded || id.Subject != p.User().ID {
				deny(http.StatusForbidden)
				return
			}
			if a == nil || a.authorizer == nil || invalid || next == nil {
				deny(http.StatusInternalServerError)
				return
			}
			var allowed bool
			var err error
			if match == policy.All {
				allowed, err = a.authorizer.CheckAll(r.Context(), p, keys...)
			} else {
				allowed, err = a.authorizer.CheckAny(r.Context(), p, keys...)
			}
			if err != nil {
				status := http.StatusInternalServerError
				if errors.Is(err, policy.ErrUnavailable) {
					status = http.StatusInternalServerError
				} else if errors.Is(err, policy.ErrUnauthenticated) {
					status = http.StatusUnauthorized
				} else if errors.Is(err, policy.ErrDenied) {
					status = http.StatusForbidden
				}
				deny(status)
				return
			}
			if !allowed {
				deny(http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
