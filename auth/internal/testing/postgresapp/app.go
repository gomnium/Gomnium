// Package postgresapp is the minimal runnable PostgreSQL/Auth example and test
// fixture. It is not a framework user-management or external-login API.
package postgresapp

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"

	"github.com/alexedwards/scs/v2"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/local"
	"github.com/gomnium/gomnium/auth/middleware/authentication"
	"github.com/gomnium/gomnium/auth/session"
	sessions "github.com/gomnium/gomnium/auth/session/postgres"
	accounts "github.com/gomnium/gomnium/auth/store/orm"
	"github.com/gomnium/gomnium/router"
	"github.com/gomnium/gomnium/router/stdlib"
)

// App keeps explicit application-owned dependencies for administration/examples.
type App struct {
	Handler      http.Handler
	Store        *accounts.Store
	Sessions     *session.Manager
	SessionStore *sessions.Store
	Service      *auth.Service
	Local        *local.Provider
}

// New creates no tables or users. Origin must satisfy Auth's existing exact
// origin policy. Only literal localhost HTTP is permitted for local development.
func New(db *sql.DB, origin string) (*App, error) {
	store, e := accounts.New(accounts.Options{DB: db, Dialect: "postgres"})
	if e != nil {
		return nil, e
	}
	passwords, e := local.New(local.Options{Store: store})
	if e != nil {
		return nil, e
	}
	svc, e := auth.NewService(auth.Options{Store: store})
	if e != nil {
		return nil, e
	}
	persistent, e := sessions.New(sessions.Options{DB: db})
	if e != nil {
		return nil, e
	}
	raw := scs.New()
	raw.Store = persistent
	browser, e := session.New(session.Options{Manager: raw, Origin: origin, AllowLocalhost: true})
	if e != nil {
		return nil, e
	}
	adapter, e := authentication.New(svc, browser)
	if e != nil {
		return nil, e
	}
	r, e := router.New("stdlib", stdlib.Options{})
	if e != nil {
		return nil, e
	}
	if e = r.Use(adapter.Middleware); e != nil {
		return nil, e
	}
	if e = r.SetGuard(adapter); e != nil {
		return nil, e
	}
	login := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		var c auth.Credentials
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if decoder.Decode(&c) != nil {
			http.Error(w, "Invalid request", 400)
			return
		}
		p, e := svc.Authenticate(r.Context(), passwords, c)
		if e != nil {
			http.Error(w, "Authentication failed", 401)
			return
		}
		if browser.Establish(r.Context(), p) != nil {
			http.Error(w, "Session unavailable", 503)
			return
		}
		w.WriteHeader(204)
	})
	logout := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := authentication.From(r)
		if !ok {
			http.Error(w, "Unauthorized", 401)
			return
		}
		// This example explicitly chooses account-wide logout. Revoke before Destroy:
		// a concurrently loaded request may still recreate its deleted SCS token.
		if store.RevokeSessions(r.Context(), p.User().ID) != nil || browser.Logout(r.Context()) != nil {
			http.Error(w, "Logout unavailable", 503)
			return
		}
		w.WriteHeader(204)
	})
	profile := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, _ := authentication.From(r)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(p.User())
	})
	if e = r.Handle("POST", "/auth/login", session.NoStore(login), router.RouteOptions{Access: router.Public}); e != nil {
		return nil, e
	}
	if e = r.Handle("POST", "/auth/logout", session.NoStore(logout), router.RouteOptions{Access: router.Secure}); e != nil {
		return nil, e
	}
	if e = r.Handle("GET", "/api/v1/profile", profile, router.RouteOptions{Access: router.Secure}); e != nil {
		return nil, e
	}
	handler, e := r.Finalize()
	if e != nil {
		return nil, e
	}
	return &App{browser.Middleware(handler), store, browser, persistent, svc, passwords}, nil
}

// Seed is an explicit trusted administrative command; repeated identifiers fail.
func (a *App) Seed(ctx context.Context, login, password string) (auth.User, error) {
	h, e := a.Local.Hash(ctx, password)
	if e != nil {
		return auth.User{}, e
	}
	return a.Store.CreateLocal(ctx, login, h)
}

// simulated is a private demonstration verifier; claims are fixed by trusted
// code, never HTTP input. It is not a real OIDC/OAuth provider or public endpoint.
type simulated struct{ claims auth.Claims }

func (s simulated) Name() string { return s.claims.Key.Provider }
func (s simulated) Verify(context.Context, auth.Credentials) (auth.Claims, error) {
	return s.claims, nil
}

// Demonstrate explicitly links simulated Google/GitHub to an authenticated local
// user, authenticates through GitHub, then observes a changed Google email without
// changing internal identity or application contact data. It is a CLI fixture.
func (a *App) Demonstrate(ctx context.Context, login, password string) (string, error) {
	p, e := a.Service.Authenticate(ctx, a.Local, auth.Credentials{Identifier: login, Password: password})
	if e != nil {
		return "", e
	}
	google := simulated{auth.Claims{Key: auth.Key{Provider: "oidc", Issuer: "https://accounts.google.com", Subject: "simulated-google-123"}, Profile: auth.Profile{Email: "john.old@example.test", EmailVerified: true}}}
	github := simulated{auth.Claims{Key: auth.Key{Provider: "github", Issuer: "https://github.com", Subject: "123456789"}}}
	if e = a.Service.LinkCredentials(ctx, p, google, auth.Credentials{}); e != nil {
		return "", e
	}
	if e = a.Service.LinkCredentials(ctx, p, github, auth.Credentials{}); e != nil {
		return "", e
	}
	byGitHub, e := a.Service.Authenticate(ctx, github, auth.Credentials{})
	if e != nil {
		return "", e
	}
	google.claims.Profile.Email = "john.new@example.test"
	byGoogle, e := a.Service.Authenticate(ctx, google, auth.Credentials{})
	if e != nil {
		return "", e
	}
	if byGitHub.User().ID != p.User().ID || byGoogle.User().ID != p.User().ID {
		return "", auth.ErrConflict
	}
	return p.User().ID, nil
}
