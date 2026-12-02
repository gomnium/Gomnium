//go:build integration

package postgres_test

import (
	"bytes"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/internal/testing/postgresapp"
	"github.com/gomnium/gomnium/auth/session"
	sessions "github.com/gomnium/gomnium/auth/session/postgres"
	accounts "github.com/gomnium/gomnium/auth/store/orm"
	"github.com/gomnium/gomnium/database/postgres"
	fixture "github.com/gomnium/gomnium/internal/testing/postgres"
)

func requireOK(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func pool(t *testing.T, url string) *sql.DB {
	t.Helper()
	d, e := postgres.New(postgres.Options{URL: url})
	requireOK(t, e)
	t.Cleanup(func() { _ = d.Close() })
	return d
}
func request(h http.Handler, method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "https://app.example"+path, bytes.NewBufferString(body))
	if method != "GET" {
		r.Header.Set("Origin", "https://app.example")
	}
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
func TestPersistentSessionIntegration(t *testing.T) {
	ctx := t.Context()
	url := fixture.Start(t)
	db1, db2 := pool(t, url), pool(t, url+"&search_path=pg_catalog")
	users, e := accounts.Migrations(db1)
	requireOK(t, e)
	_, e = users.Up(ctx)
	requireOK(t, e)
	migrations, e := sessions.Migrations(db1)
	requireOK(t, e)
	_, e = migrations.Up(ctx)
	requireOK(t, e)
	app1, e := postgresapp.New(db1, "https://app.example")
	requireOK(t, e)
	app2, e := postgresapp.New(db2, "https://app.example")
	requireOK(t, e)
	user, e := app1.Seed(ctx, "demo", "a long example password")
	requireOK(t, e)
	login := func(h http.Handler) *http.Cookie {
		t.Helper()
		w := request(h, "POST", "/auth/login", `{"Identifier":"demo","Password":"a long example password"}`, nil)
		if w.Code != 204 {
			t.Fatal("login", w.Code)
		}
		cookies := w.Result().Cookies()
		if len(cookies) != 1 {
			t.Fatal("cookie missing")
		}
		cookie := cookies[0]
		if !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" || cookie.Domain != "" {
			t.Fatal("cookie protections changed")
		}
		return cookie
	}
	t.Run("RouterAcrossManagers", func(t *testing.T) {
		if w := request(app1.Handler, "GET", "/api/v1/profile", "", nil); w.Code != 401 {
			t.Fatal(w.Code)
		}
		cookie := login(app1.Handler)
		w := request(app2.Handler, "GET", "/api/v1/profile", "", cookie)
		if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte(user.ID)) || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("cross-instance profile", w.Code)
		}
		requireOK(t, app2.Store.SetDisabled(ctx, user.ID, true))
		if w = request(app1.Handler, "GET", "/api/v1/profile", "", cookie); w.Code != 401 {
			t.Fatal("disabled user accepted", w.Code)
		}
		requireOK(t, app1.Store.SetDisabled(ctx, user.ID, false))
		if w = request(app2.Handler, "GET", "/api/v1/profile", "", cookie); w.Code != 401 {
			t.Fatal("old session restored", w.Code)
		}
		cookie = login(app1.Handler)
		w = request(app2.Handler, "POST", "/auth/logout", "", cookie)
		if w.Code != 204 {
			t.Fatal(w.Code)
		}
		if w = request(app1.Handler, "GET", "/api/v1/profile", "", cookie); w.Code != 401 {
			t.Fatal("logout failed", w.Code)
		}
		r := httptest.NewRequest("POST", "https://app.example/auth/login", nil)
		w = httptest.NewRecorder()
		app1.Handler.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatal("CSRF weakened", w.Code)
		}
	})
	t.Run("RenewalAcrossManagers", func(t *testing.T) {
		cookie := login(app1.Handler)
		principal, e := app1.Service.Authenticate(ctx, app1.Local, auth.Credentials{Identifier: "demo", Password: "a long example password"})
		requireOK(t, e)
		handler := app1.Sessions.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if e := app1.Sessions.Establish(r.Context(), principal); e != nil {
				t.Error(e)
			}
			w.WriteHeader(204)
		}))
		renewed := request(handler, "POST", "/renew", "", cookie)
		if renewed.Code != 204 {
			t.Fatal(renewed.Code)
		}
		cookies := renewed.Result().Cookies()
		if len(cookies) != 1 || cookies[0].Value == cookie.Value {
			t.Fatal("session token not rotated")
		}
		if response := request(app2.Handler, "GET", "/api/v1/profile", "", cookie); response.Code != 401 {
			t.Fatal("old token still valid", response.Code)
		}
		if response := request(app2.Handler, "GET", "/api/v1/profile", "", cookies[0]); response.Code != 200 {
			t.Fatal("renewed session missing across instances", response.Code)
		}
	})
	t.Run("ExpiredSecureSession", func(t *testing.T) {
		cookie := login(app1.Handler)
		_, e := db2.ExecContext(ctx, `UPDATE public.gomnium_auth_sessions SET expiry=clock_timestamp()-interval '1 second'`)
		requireOK(t, e)
		if w := request(app2.Handler, "GET", "/api/v1/profile", "", cookie); w.Code != 401 {
			t.Fatal("expired session authorized", w.Code)
		}
		// Drain expired rows so bounded-cleanup assertions below have a known count.
		for {
			n, e := app1.SessionStore.Cleanup(ctx, 1000)
			requireOK(t, e)
			if n == 0 {
				break
			}
		}
	})
	t.Run("ExplicitSimulationStableUser", func(t *testing.T) {
		id, e := app1.Demonstrate(ctx, "demo", "a long example password")
		requireOK(t, e)
		if id != user.ID {
			t.Fatal("linked identity changed internal user")
		}
	})
	t.Run("ExpiryDeletionCleanupAndMigrationSafety", func(t *testing.T) {
		s1, s2 := app1.SessionStore, app2.SessionStore
		requireOK(t, s1.Commit("expired-test", []byte("opaque"), time.Now().Add(-time.Second)))
		if _, exists, e := s2.Find("expired-test"); e != nil || exists {
			t.Fatal("expired record readable", e)
		}
		n, e := s2.Cleanup(ctx, 1)
		requireOK(t, e)
		if n != 1 {
			t.Fatal(n)
		}
		requireOK(t, s1.Commit("live-test", []byte("opaque"), time.Now().Add(time.Hour)))
		if b, exists, e := s2.Find("live-test"); e != nil || !exists || string(b) != "opaque" {
			t.Fatal("durability failed", e)
		}
		requireOK(t, migrations.Validate()) // No automatic destructive Down exists.
		requireOK(t, s2.Delete("live-test"))
		requireOK(t, s1.Delete("live-test"))
		result, e := migrations.Up(ctx)
		requireOK(t, e)
		if len(result) != 0 {
			t.Fatal("repeated Up changed schema")
		}
	})
	t.Run("ConcurrentLogoutLateSave", func(t *testing.T) {
		for _, policy := range []bool{false, true} {
			t.Run(map[bool]string{false: "ordinary-SCS", true: "authoritative-revocation"}[policy], func(t *testing.T) {
				principal, e := app1.Service.Authenticate(ctx, app1.Local, auth.Credentials{Identifier: "demo", Password: "a long example password"})
				requireOK(t, e)
				managers := make([]*session.Manager, 2)
				for i, store := range []*sessions.Store{app1.SessionStore, app2.SessionStore} {
					raw := scs.New()
					raw.Store = store
					managers[i], e = session.New(session.Options{Manager: raw, Origin: "https://app.example"})
					requireOK(t, e)
				}
				loaded, release := make(chan struct{}), make(chan struct{})
				makeHandler := func(m *session.Manager) http.Handler {
					return m.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						switch r.URL.Path {
						case "/login":
							if e := m.Establish(r.Context(), principal); e != nil {
								t.Error(e)
							}
						case "/slow":
							if _, e := m.Read(r); e != nil {
								t.Error(e)
							}
							close(loaded)
							<-release
						case "/logout":
							if policy {
								if e := app2.Store.RevokeSessions(r.Context(), user.ID); e != nil {
									t.Error(e)
								}
							}
							if e := m.Logout(r.Context()); e != nil {
								t.Error(e)
							}
						case "/profile":
							record, e := m.Read(r)
							if e == nil {
								_, e = app2.Service.Resume(r.Context(), record)
							}
							if e != nil {
								w.WriteHeader(401)
								return
							}
						}
						w.WriteHeader(204)
					}))
				}
				h1, h2 := makeHandler(managers[0]), makeHandler(managers[1])
				w := request(h1, "POST", "/login", "", nil)
				if w.Code != 204 {
					t.Fatal(w.Code)
				}
				cookie := w.Result().Cookies()[0]
				done := make(chan *httptest.ResponseRecorder, 1)
				go func() { done <- request(h1, "GET", "/slow", "", cookie) }()
				<-loaded
				logout := request(h2, "POST", "/logout", "", cookie)
				// Always release the in-flight request before any fatal test assertion.
				before := request(h2, "GET", "/profile", "", cookie)
				close(release)
				slow := <-done
				if logout.Code != 204 || before.Code != 401 || slow.Code != 204 {
					t.Fatal("load/delete sequence failed", logout.Code, before.Code, slow.Code)
				}
				after := request(h2, "GET", "/profile", "", cookie)
				expected := 204
				if policy {
					expected = 401
				}
				if after.Code != expected {
					t.Fatalf("late save = %d, want %d", after.Code, expected)
				}
			})
		}
	})
}
