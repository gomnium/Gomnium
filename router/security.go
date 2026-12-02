package router

import (
	"context"
	"errors"
	"net/http"
)

var (
	ErrUnauthenticated = errors.New("router: authentication required")
	ErrForbidden       = errors.New("router: authorization denied")
)

// Identity is a validated principal identifier, not a credential. Subject must
// be nonempty on successful guard return. Auth providers may put additional typed
// claims in a request context through trusted inherited middleware if necessary.
type Identity struct{ Subject string }

// Guard authenticates and authorizes a request against a metadata copy. It must
// be concurrency-safe and trusted. Return ErrUnauthenticated for missing/invalid
// credentials (401), ErrForbidden for insufficient permissions (403), or another
// error for a safe 500. Router cannot prove a guard's authentication is correct.
type Guard interface {
	Check(*http.Request, Route) (Identity, error)
}

// GuardFunc adapts an application security check.
type GuardFunc func(*http.Request, Route) (Identity, error)

func (f GuardFunc) Check(r *http.Request, info Route) (Identity, error) { return f(r, info) }

// IdentityFrom returns the successfully validated principal downstream of a guard.
func IdentityFrom(r *http.Request) (Identity, bool) {
	id, ok := r.Context().Value(identityKey{}).(Identity)
	return id, ok
}

// ErrorHandler writes a security response for the safe status it receives. It
// must not serve protected content. Implementations must be concurrency-safe.
type ErrorHandler func(http.ResponseWriter, *http.Request, int)

func defaultError(w http.ResponseWriter, r *http.Request, status int) {
	http.Error(w, http.StatusText(status), status)
}

func protect(next http.Handler, guard Guard, info Route, onError ErrorHandler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := guard.Check(r, cloneRoute(info))
		if err != nil || id.Subject == "" {
			status := http.StatusInternalServerError
			if errors.Is(err, ErrUnauthenticated) {
				status = http.StatusUnauthorized
			} else if errors.Is(err, ErrForbidden) {
				status = http.StatusForbidden
			}
			onError(w, r, status)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), identityKey{}, id)))
	})
}
