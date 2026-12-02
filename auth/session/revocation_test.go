package session_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/alexedwards/scs/v2"
	scsmemory "github.com/alexedwards/scs/v2/memstore"
	"github.com/gomnium/gomnium/auth"
	accounts "github.com/gomnium/gomnium/auth/internal/testing/memstore"
	"github.com/gomnium/gomnium/auth/session"
)

// These tests intentionally demonstrate SCS's last-write-wins store semantics.
// No production session implementation or scheduler sleeps are used to hide it.
func TestConcurrentSCSRevocationSemantics(t *testing.T) {
	for _, operation := range []string{"logout", "renew"} {
		for _, policy := range []bool{false, true} {
			name := operation + "/ordinary"
			if policy {
				name = operation + "/application-barrier"
			}
			t.Run(name, func(t *testing.T) {
				ctx := context.Background()
				users := accounts.New()
				users.Add("42", "demo", "unused-test-hash")
				service, err := auth.NewService(auth.Options{Store: users})
				if err != nil {
					t.Fatal(err)
				}
				fresh := func() auth.Principal {
					p, err := service.Resume(ctx, auth.SessionRecord{UserID: "42", Key: auth.Key{Provider: "local", Issuer: "local", Subject: "42"}, AuthenticatedAt: time.Now()})
					if err != nil {
						t.Fatal(err)
					}
					return p
				}
				initial := fresh()
				raw := scs.New()
				raw.Store = scsmemory.NewWithCleanupInterval(0)
				m, err := session.New(session.Options{Manager: raw, Origin: "https://app.example"})
				if err != nil {
					t.Fatal(err)
				}
				loaded, release := make(chan struct{}), make(chan struct{})
				handler := m.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					switch r.URL.Path {
					case "/login":
						if err := m.Establish(r.Context(), initial); err != nil {
							t.Error(err)
						}
					case "/slow":
						record, err := m.Read(r)
						if err != nil || record.UserID != "42" {
							t.Error("initial request load", err)
						}
						close(loaded)
						<-release
					case "/logout":
						if policy {
							users.Revoke("42")
						}
						if err := m.Logout(r.Context()); err != nil {
							t.Error(err)
						}
					case "/renew":
						if policy {
							users.Revoke("42")
						}
						if err := m.Establish(r.Context(), fresh()); err != nil {
							t.Error(err)
						}
					case "/profile":
						record, err := m.Read(r)
						if err == nil {
							_, err = service.Resume(r.Context(), record)
						}
						if err != nil {
							http.Error(w, "Unauthorized", 401)
							return
						}
					}
					w.WriteHeader(204)
				}))
				request := func(path string, cookie *http.Cookie) *httptest.ResponseRecorder {
					req := httptest.NewRequest("POST", "https://app.example"+path, nil)
					req.Header.Set("Origin", "https://app.example")
					if cookie != nil {
						req.AddCookie(cookie)
					}
					w := httptest.NewRecorder()
					handler.ServeHTTP(w, req)
					return w
				}
				login := request("/login", nil)
				if login.Code != 204 {
					t.Fatal(login.Code)
				}
				cookie := login.Result().Cookies()[0]
				if !cookie.Secure || !cookie.HttpOnly || cookie.Domain != "" || cookie.SameSite != http.SameSiteLaxMode {
					t.Fatal("cookie restrictions")
				}
				done := make(chan *httptest.ResponseRecorder, 1)
				go func() { done <- request("/slow", cookie) }()
				<-loaded
				changed := request("/"+operation, cookie)
				if changed.Code != 204 {
					close(release)
					<-done
					t.Fatal(changed.Code)
				}
				before := request("/profile", cookie)
				if before.Code != 401 {
					close(release)
					<-done
					t.Fatal("deleted token usable before stale commit", before.Code)
				}
				if operation == "logout" {
					expired := changed.Result().Cookies()
					if len(expired) != 1 || expired[0].MaxAge >= 0 {
						t.Error("logout cookie not expired")
					}
				}
				close(release)
				slow := <-done
				if slow.Code != 204 {
					t.Fatal(slow.Code)
				}
				// IdleTimeout marks even read-only loaded requests modified. Their late SCS
				// commit can recreate the deleted token. An application barrier rejects the
				// resurrected record at the next Service.Resume, not by changing SCS itself.
				after := request("/profile", cookie)
				want := 204
				if policy {
					want = 401
				}
				if after.Code != want {
					t.Fatalf("late commit got %d want %d", after.Code, want)
				}
				if operation == "renew" {
					cookies := changed.Result().Cookies()
					if len(cookies) != 1 || cookies[0].Value == cookie.Value {
						t.Fatal("token not renewed")
					}
					if response := request("/profile", cookies[0]); response.Code != 204 {
						t.Fatal("fresh token denied", response.Code)
					}
				}
			})
		}
	}
}
