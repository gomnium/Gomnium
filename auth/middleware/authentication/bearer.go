package authentication

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/apikey"
	"github.com/gomnium/gomnium/router"
)

// APIKeys verifies a credential and accounts for one matched business endpoint.
type APIKeys interface {
	Admit(context.Context, string, router.Route) (auth.SessionRecord, error)
}

// APIKeyAccess marks a secure business group as available to machine identities.
const APIKeyAccess = "api-key"

// BrowserOrAPIKeys installs the normal SCS and origin checks for browser requests.
// Bearer credentials may enter only tagged Secure routes. Both paths establish
// a verified principal before the ordinary router guard and RBAC middleware.
func (a *Adapter) BrowserOrAPIKeys(browser router.Middleware, keys APIKeys) router.Middleware {
	return func(next http.Handler) http.Handler {
		browserHandler := browser(a.Middleware(next))
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			values := r.Header.Values("Authorization")
			if len(values) == 0 {
				browserHandler.ServeHTTP(w, r)
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Referrer-Policy", "no-referrer")
			deny := func() {
				w.Header().Set("WWW-Authenticate", "Bearer")
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
			}
			if len(values) != 1 || len(r.Header.Values("Cookie")) != 0 {
				deny()
				return
			}
			scheme, token, ok := strings.Cut(values[0], " ")
			info, matched := router.RouteInfo(r)
			if !ok || !strings.EqualFold(scheme, "Bearer") || !matched || info.Access != router.Secure || !slices.Contains(info.Tags, APIKeyAccess) {
				deny()
				return
			}
			if auth.Nil(keys) {
				http.Error(w, "Service unavailable", http.StatusServiceUnavailable)
				return
			}
			record, err := keys.Admit(r.Context(), token, info)
			var limited apikey.Limited
			if errors.As(err, &limited) {
				w.Header().Set("Retry-After", strconv.Itoa(max(1, limited.RetryAfter)))
				http.Error(w, "Too many requests", http.StatusTooManyRequests)
				return
			}
			if errors.Is(err, auth.ErrCredentials) || errors.Is(err, auth.ErrDisabled) || errors.Is(err, auth.ErrExpired) {
				deny()
				return
			}
			if err != nil {
				http.Error(w, "Service unavailable", http.StatusServiceUnavailable)
				return
			}
			if record.Key.Provider != apikey.Provider || record.Key.Issuer != apikey.Issuer {
				deny()
				return
			}
			p, err := a.service.Resume(r.Context(), record)
			st := state{principal: p, err: err, header: w.Header()}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), contextKey{}, st)))
		})
	}
}
