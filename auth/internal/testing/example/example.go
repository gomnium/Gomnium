// Package example is a runnable-flow test fixture, not durable account storage.
package example

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/alexedwards/scs/v2"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/internal/testing/issuer"
	accounts "github.com/gomnium/gomnium/auth/internal/testing/memstore"
	"github.com/gomnium/gomnium/auth/local"
	"github.com/gomnium/gomnium/auth/middleware/authentication"
	"github.com/gomnium/gomnium/auth/oidc"
	"github.com/gomnium/gomnium/auth/session"
	"github.com/gomnium/gomnium/router"
	"github.com/gomnium/gomnium/router/stdlib"
)

// App exposes fixture dependencies for the executable security regression tests.
type App struct {
	Handler  http.Handler
	Store    *accounts.Store
	Sessions *session.Manager
	Service  *auth.Service
}

// New requires a literal loopback origin. Password is supplied by caller. This
// example intentionally provisions local demo accounts only; external provisioning
// is denied, so an unlinked OIDC identity cannot silently take over by email.
func New(origin, password string, i *issuer.Issuer) (*App, error) {
	store := accounts.New()
	passwords, e := local.New(local.Options{Store: store})
	if e != nil {
		return nil, e
	}
	hash, e := passwords.Hash(context.Background(), password)
	if e != nil {
		return nil, e
	}
	store.Add("42", "demo", hash)
	tx, _ := auth.NewMemoryTransactions(100)
	svc, e := auth.NewService(auth.Options{Store: store, Transactions: tx})
	if e != nil {
		return nil, e
	}
	sessions, e := session.New(session.Options{Manager: scs.New(), Origin: origin, AllowLocalhost: true})
	if e != nil {
		return nil, e
	}
	adapter, e := authentication.New(svc, sessions)
	if e != nil {
		return nil, e
	}
	i.Callback = origin + "/auth/oidc/callback"
	oidcProvider, e := oidc.New(oidc.Options{Issuer: i.Server.URL, ClientID: "client", ClientSecret: auth.Random(), RedirectURL: i.Callback, AllowLocalhost: true, Scopes: []string{"email", "profile"}})
	if e != nil {
		return nil, e
	}
	r, e := router.New("stdlib", stdlib.Options{})
	if e != nil {
		return nil, e
	}
	if e = r.SetGuard(adapter); e != nil {
		return nil, e
	}
	if e = r.Use(adapter.Middleware); e != nil {
		return nil, e
	}
	add := func(method, path string, access router.AccessPolicy, h http.HandlerFunc) error {
		return r.Handle(method, path, session.NoStore(h), router.RouteOptions{Access: access})
	}
	login := func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		var c auth.Credentials
		if json.NewDecoder(r.Body).Decode(&c) != nil {
			http.Error(w, "Invalid request", 400)
			return
		}
		p, e := svc.Authenticate(r.Context(), passwords, c)
		if e != nil {
			http.Error(w, "Authentication failed", 401)
			return
		}
		if e = sessions.Establish(r.Context(), p); e != nil {
			http.Error(w, "Session unavailable", 503)
			return
		}
		w.WriteHeader(204)
	}
	begin := func(w http.ResponseWriter, r *http.Request) {
		raw, e := svc.Begin(r.Context(), oidcProvider, sessions.Binding(r.Context()))
		if e != nil {
			http.Error(w, "Login unavailable", 503)
			return
		}
		http.Redirect(w, r, raw, 303)
	}
	callback := func(w http.ResponseWriter, r *http.Request) {
		current, _ := authentication.From(r)
		p, e := svc.Complete(r.Context(), oidcProvider, sessions.Binding(r.Context()), r.URL.Query(), current)
		if e != nil {
			http.Error(w, "Authentication failed", 401)
			return
		}
		if e = sessions.Establish(r.Context(), p); e != nil {
			http.Error(w, "Session unavailable", 503)
			return
		}
		http.Redirect(w, r, "/api/v1/profile", 303)
	}
	link := func(w http.ResponseWriter, r *http.Request) {
		current, _ := authentication.From(r)
		raw, e := svc.BeginLink(r.Context(), oidcProvider, sessions.Binding(r.Context()), current)
		if e != nil {
			http.Error(w, "Recent authentication required", 401)
			return
		}
		http.Redirect(w, r, raw, 303)
	}
	logout := func(w http.ResponseWriter, r *http.Request) {
		if sessions.Logout(r.Context()) != nil {
			http.Error(w, "Session unavailable", 503)
			return
		}
		w.WriteHeader(204)
	}
	profile := func(w http.ResponseWriter, r *http.Request) {
		p, _ := authentication.From(r)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(p.User())
	}
	for _, route := range []struct {
		method, path string
		access       router.AccessPolicy
		h            http.HandlerFunc
	}{{"POST", "/auth/local/login", router.Public, login}, {"GET", "/auth/oidc/login", router.Public, begin}, {"GET", "/auth/oidc/callback", router.Public, callback}, {"POST", "/auth/link/oidc", router.Secure, link}, {"GET", "/api/v1/profile", router.Secure, profile}, {"POST", "/auth/logout", router.Secure, logout}} {
		if e = add(route.method, route.path, route.access, route.h); e != nil {
			return nil, e
		}
	}
	h, e := r.Finalize()
	if e != nil {
		return nil, e
	}
	return &App{Handler: sessions.Middleware(h), Store: store, Sessions: sessions, Service: svc}, nil
}
