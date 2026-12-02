package authentication_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/gomnium/gomnium/auth"
	accounts "github.com/gomnium/gomnium/auth/internal/testing/memstore"
	"github.com/gomnium/gomnium/auth/middleware/authentication"
	"github.com/gomnium/gomnium/auth/session"
	"github.com/gomnium/gomnium/router"
	"github.com/gomnium/gomnium/router/stdlib"
)

func TestResponseCachingBoundaries(t *testing.T) {
	store := accounts.New()
	store.Add("42", "demo", "unused-test-hash")
	service, err := auth.NewService(auth.Options{Store: store})
	if err != nil {
		t.Fatal(err)
	}
	principal, err := service.Resume(context.Background(), auth.SessionRecord{UserID: "42", Key: auth.Key{Provider: "local", Issuer: "local", Subject: "42"}, AuthenticatedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	m, err := session.New(session.Options{Manager: scs.New(), Origin: "https://app.example"})
	if err != nil {
		t.Fatal(err)
	}
	adapter, _ := authentication.New(service, m)
	r, _ := router.New("stdlib", stdlib.Options{})
	r.SetGuard(adapter)
	r.Use(adapter.Middleware)
	add := func(method, path string, access router.AccessPolicy, h http.Handler) {
		t.Helper()
		if err := r.Handle(method, path, h, router.RouteOptions{Access: access}); err != nil {
			t.Fatal(err)
		}
	}
	add("GET", "/assets/app.css", router.Public, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=3600")
		w.Header().Set("Referrer-Policy", "strict-origin")
		w.Write([]byte("body{}"))
	}))
	add("POST", "/login", router.Public, session.NoStore(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("fail") != "" {
			http.Error(w, "Invalid credentials", 401)
			return
		}
		if err := m.Establish(r.Context(), principal); err != nil {
			t.Error(err)
		}
		w.WriteHeader(204)
	})))
	add("GET", "/callback", router.Public, session.NoStore(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "Invalid state", 401) })))
	add("GET", "/profile", router.Secure, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := authentication.From(r); !ok {
			t.Error("principal missing")
		}
		w.Write([]byte("profile"))
	}))
	add("POST", "/logout", router.Secure, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := m.Logout(r.Context()); err != nil {
			t.Error(err)
		}
		w.WriteHeader(204)
	}))
	finalized, err := r.Finalize()
	if err != nil {
		t.Fatal(err)
	}
	handler := m.Middleware(finalized)
	request := func(method, path, origin string, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "https://app.example"+path, nil)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}
	sensitive := func(w *httptest.ResponseRecorder, want int) {
		t.Helper()
		if w.Code != want || !strings.Contains(strings.Join(w.Header().Values("Cache-Control"), ","), "no-store") || w.Header().Get("Referrer-Policy") != "no-referrer" {
			t.Fatalf("sensitive response: %d %v", w.Code, w.Header())
		}
	}
	asset := func(cookie *http.Cookie) {
		t.Helper()
		w := request("GET", "/assets/app.css", "", cookie)
		if w.Code != 200 || strings.Contains(strings.Join(w.Header().Values("Cache-Control"), ","), "no-store") || !strings.Contains(w.Header().Get("Cache-Control"), "public") || w.Header().Get("Referrer-Policy") != "strict-origin" {
			t.Fatalf("public asset policy changed: %d %v", w.Code, w.Header())
		}
		if cookie == nil && len(w.Result().Cookies()) != 0 {
			t.Fatal("anonymous asset created session")
		}
	}
	asset(nil)
	sensitive(request("GET", "/profile", "", nil), 401)
	sensitive(request("POST", "/login?fail=1", "https://app.example", nil), 401)
	sensitive(request("GET", "/callback", "", nil), 401)
	sensitive(request("POST", "/login", "https://evil.example", nil), 403)
	sensitive(request("POST", "/login", "", nil), 403)
	login := request("POST", "/login", "https://app.example", nil)
	sensitive(login, 204)
	cookies := login.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatal("login cookie")
	}
	cookie := cookies[0]
	if !cookie.HttpOnly || !cookie.Secure || cookie.Domain != "" || cookie.Path != "/" || cookie.SameSite != http.SameSiteLaxMode {
		t.Fatal("cookie policy")
	}
	asset(cookie)
	sensitive(request("GET", "/profile", "", cookie), 200)
	sensitive(request("POST", "/logout", "https://app.example", cookie), 204)
	sensitive(request("GET", "/profile", "", cookie), 401)
}
