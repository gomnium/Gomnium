package session_test

import (
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/session"
)

type badStore struct{}

func (badStore) Find(string) ([]byte, bool, error)      { return nil, false, errors.New("secret") }
func (badStore) Commit(string, []byte, time.Time) error { return errors.New("secret") }
func (badStore) Delete(string) error                    { return errors.New("secret") }
func TestOptions(t *testing.T) {
	for _, o := range []session.Options{{}, {Origin: "http://remote.example", Manager: testManager(badStore{})}, {Origin: "https://app.example/path", Manager: testManager(badStore{})}, {Origin: "https://app.example", Manager: testManager(badStore{}), Lifetime: -1}, {Origin: "https://app.example", Manager: testManager(badStore{}), Lifetime: 25 * time.Hour}, {Origin: "https://user@host", Manager: testManager(badStore{})}} {
		if _, e := session.New(o); !errors.Is(e, auth.ErrConfiguration) {
			t.Fatal(e)
		}
	}
	m, e := session.New(session.Options{Origin: "https://app.example", Manager: scs.New()})
	if e != nil {
		t.Fatal(e)
	}
	w := httptest.NewRecorder()
	h := m.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a := m.Binding(r.Context())
		if a != m.Binding(r.Context()) {
			t.Error("binding changed")
		}
		if _, e := m.Read(r); !errors.Is(e, auth.ErrCredentials) {
			t.Error(e)
		}
		if e := m.Establish(r.Context(), auth.Principal{}); !errors.Is(e, auth.ErrCredentials) {
			t.Error(e)
		}
	}))
	h.ServeHTTP(w, httptest.NewRequest("GET", "https://app.example", nil))
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteLaxMode || cookies[0].Name != "__Host-gomnium" {
		t.Fatal("cookie policy")
	}
	for _, origin := range []string{"", "https://evil.example"} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "https://app.example", nil)
		r.Header.Set("Origin", origin)
		h.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatal("CSRF", w.Code)
		}
	}
}
func TestStoreFailure(t *testing.T) {
	m, e := session.New(session.Options{Manager: testManager(badStore{}), Origin: "https://app.example"})
	if e != nil {
		t.Fatal(e)
	}
	h := m.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { m.Binding(r.Context()) }))
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "https://app.example", nil)
	r.AddCookie(&http.Cookie{Name: "__Host-gomnium", Value: "invalid"})
	h.ServeHTTP(w, r)
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("store error caching")
	}
	if w.Code != 503 {
		t.Fatal(w.Code)
	}
}

func testManager(store scs.Store) *scs.SessionManager { m := scs.New(); m.Store = store; return m }

func TestLogoutAudit(t *testing.T) {
	var buffer strings.Builder
	m, e := session.New(session.Options{Manager: scs.New(), Origin: "https://app.example", Logger: slog.New(slog.NewJSONHandler(&buffer, nil))})
	if e != nil {
		t.Fatal(e)
	}
	h := m.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.Binding(r.Context())
		if e := m.Logout(r.Context()); e != nil {
			t.Error(e)
		}
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "https://app.example", nil))
	if !strings.Contains(buffer.String(), "session_invalidated") {
		t.Fatal("audit")
	}
}
