// Package session integrates established SCS server-side sessions with Auth.
package session

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/gomnium/gomnium/auth"
)

// Sessions is the trusted application-session boundary used by Router middleware.
// Implementations must support server-side revocation, expiry and renewal.
type Sessions interface {
	Read(*http.Request) (auth.SessionRecord, error)
}

// Options requires an application-owned initialized SCS manager and exact public
// Origin. Configure it before New, then use it exclusively through this adapter.
// Its store handles capacity, availability and lifecycle; no store is created.
type Options struct {
	Logger         *slog.Logger
	Manager        *scs.SessionManager
	Origin         string
	Lifetime       time.Duration
	AllowLocalhost bool
}

// Manager enforces browser security policy around an application-owned SCS manager.
// Construct before use, then share concurrently; store lifecycle stays with its owner.
type Manager struct {
	manager *scs.SessionManager
	origin  string
	log     *slog.Logger
}

// New validates and copies explicit SCS configuration without creating workers.
func New(o Options) (*Manager, error) {
	u, e := url.Parse(o.Origin)
	if e != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Path != "" || u.Opaque != "" {
		return nil, auth.ErrConfiguration
	}
	secure := u.Scheme == "https"
	if !secure && !(o.AllowLocalhost && u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1")) {
		return nil, auth.ErrConfiguration
	}
	if o.Manager == nil || auth.Nil(o.Manager.Store) || auth.Nil(o.Manager.Codec) || o.Lifetime < 0 || o.Lifetime > 24*time.Hour {
		return nil, auth.ErrConfiguration
	}
	if o.Lifetime == 0 {
		o.Lifetime = 8 * time.Hour
	}
	// Copy configuration without constructing or taking ownership of SCS workers.
	configured := *o.Manager
	m := &configured
	m.Lifetime = o.Lifetime
	m.IdleTimeout = 30 * time.Minute
	m.Cookie.Name = "__Host-gomnium"
	if !secure {
		m.Cookie.Name = "gomnium-dev"
	}
	m.Cookie.Secure = secure
	m.Cookie.HttpOnly = true
	m.Cookie.Path = "/"
	m.Cookie.Domain = ""
	m.Cookie.SameSite = http.SameSiteLaxMode
	m.HashTokenInStore = true
	m.ErrorFunc = func(w http.ResponseWriter, r *http.Request, _ error) {
		sensitive(w.Header())
		http.Error(w, "Session unavailable", 503)
	}
	return &Manager{manager: m, origin: o.Origin, log: o.Logger}, nil
}

// Middleware loads/saves SCS and requires exact Origin on all unsafe requests,
// including login/link/logout. Nonbrowser callers need a separate auth path;
// CORS is not a substitute. OAuth GET callbacks use state/PKCE/nonce instead.
func (m *Manager) Middleware(next http.Handler) http.Handler {
	protected := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(context.WithValue(r.Context(), responseKey{}, w.Header()))
		r = r.WithContext(context.WithValue(r.Context(), browserKey{}, r.UserAgent()))
		if r.Method != "GET" && r.Method != "HEAD" && r.Method != "OPTIONS" {
			sensitive(w.Header())
			if len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != m.origin {
				http.Error(w, "Forbidden", 403)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
	return m.manager.LoadAndSave(protected)
}

// Binding returns or creates browser-binding state inside loaded SCS context.
func (m *Manager) Binding(ctx context.Context) string {
	markSensitive(ctx)
	v := m.manager.GetString(ctx, "auth_binding")
	if v == "" {
		v = auth.Random()
		m.manager.Put(ctx, "auth_binding", v)
	}
	return v
}

// Establish rotates the session ID and binding after every successful login.
func (m *Manager) Establish(ctx context.Context, p auth.Principal) error {
	markSensitive(ctx)
	if !p.Valid() {
		return auth.ErrCredentials
	}
	if e := m.manager.RenewToken(ctx); e != nil {
		return auth.ErrUnavailable
	}
	r := p.Session()
	m.manager.Put(ctx, "auth_user", r.UserID)
	m.manager.Put(ctx, "auth_provider", r.Key.Provider)
	m.manager.Put(ctx, "auth_issuer", r.Key.Issuer)
	m.manager.Put(ctx, "auth_subject", r.Key.Subject)
	m.manager.Put(ctx, "auth_at", r.AuthenticatedAt.UnixNano())
	agent, _ := ctx.Value(browserKey{}).(string)
	m.manager.Put(ctx, "auth_browser", browserName(agent))
	m.manager.Put(ctx, "auth_binding", auth.Random())
	return nil
}

// Read retrieves server-side references inside loaded SCS context.
func (m *Manager) Read(r *http.Request) (auth.SessionRecord, error) {
	ctx := r.Context()
	v := auth.SessionRecord{UserID: m.manager.GetString(ctx, "auth_user"), Key: auth.Key{Provider: m.manager.GetString(ctx, "auth_provider"), Issuer: m.manager.GetString(ctx, "auth_issuer"), Subject: m.manager.GetString(ctx, "auth_subject")}, AuthenticatedAt: time.Unix(0, m.manager.GetInt64(ctx, "auth_at"))}
	if v.UserID == "" || m.manager.GetInt64(ctx, "auth_at") == 0 {
		return auth.SessionRecord{}, auth.ErrCredentials
	}
	return v, nil
}

// Logout destroys server-side state; enclosing Middleware expires the cookie.
func (m *Manager) Logout(ctx context.Context) error {
	markSensitive(ctx)
	if m.manager.Destroy(ctx) != nil {
		return auth.ErrUnavailable
	}
	if m.log != nil {
		m.log.InfoContext(ctx, "authentication event", "reason", "session_invalidated")
	}
	return nil
}

type responseKey struct{}
type browserKey struct{}

// Keep only a coarse display label. The browser family is advisory and never
// participates in session identity, device counting or authorization.
func browserName(agent string) string {
	for _, family := range []struct{ marker, name string }{
		{"Edg/", "Edge"}, {"EdgA/", "Edge"}, {"EdgiOS/", "Edge"},
		{"Firefox/", "Firefox"}, {"FxiOS/", "Firefox"},
		{"Chrome/", "Chrome"}, {"CriOS/", "Chrome"}, {"Safari/", "Safari"},
	} {
		if strings.Contains(agent, family.marker) {
			return family.name
		}
	}
	return ""
}

func sensitive(header http.Header) {
	header.Set("Cache-Control", "no-store")
	header.Set("Referrer-Policy", "no-referrer")
}
func markSensitive(ctx context.Context) {
	if header, ok := ctx.Value(responseKey{}).(http.Header); ok {
		sensitive(header)
	}
}

// NoStore protects all success/failure responses of explicitly registered Public
// authentication endpoints, including failures before session methods are called.
// It preserves writer capabilities. Apply to login/callback/recovery endpoints;
// do not apply globally to unrelated Public static resources.
func NoStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { sensitive(w.Header()); next.ServeHTTP(w, r) })
}
