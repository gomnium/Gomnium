package authentication_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/internal/testing/example"
	"github.com/gomnium/gomnium/auth/internal/testing/issuer"
	accounts "github.com/gomnium/gomnium/auth/internal/testing/memstore"
	"github.com/gomnium/gomnium/auth/middleware/authentication"
	"github.com/gomnium/gomnium/router"
	"github.com/gomnium/gomnium/router/stdlib"
)

func TestEndToEnd(t *testing.T) {
	i := issuer.New()
	defer i.Close()
	server := httptest.NewUnstartedServer(http.NotFoundHandler())
	origin := "http://" + server.Listener.Addr().String()
	app, e := example.New(origin, "example-only long passphrase", i)
	if e != nil {
		t.Fatal(e)
	}
	server.Config.Handler = app.Handler
	server.Start()
	defer server.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	request := func(method, path, body string, originHeader bool) *http.Response {
		t.Helper()
		req, _ := http.NewRequest(method, server.URL+path, strings.NewReader(body))
		if originHeader {
			req.Header.Set("Origin", origin)
		}
		resp, e := client.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		return resp
	}
	expect := func(resp *http.Response, want int) {
		t.Helper()
		if resp.StatusCode != want {
			t.Fatalf("%s: got %d want %d", resp.Request.URL.Path, resp.StatusCode, want)
		}
	}
	expect(request("GET", "/api/v1/profile", "", false), 401)
	expect(request("POST", "/auth/local/login", `{"Identifier":"demo","Password":"example-only long passphrase"}`, false), 403)
	expect(request("POST", "/auth/local/login", `{`, true), 400)
	expect(request("POST", "/auth/local/login", `{"Identifier":"demo","Password":"wrong"}`, true), 401)
	expect(request("POST", "/auth/local/login", `{"Identifier":"demo","Password":"example-only long passphrase"}`, true), 204)
	profile := request("GET", "/api/v1/profile", "", false)
	expect(profile, 200)
	var cookie *http.Cookie
	for _, c := range jar.Cookies(profile.Request.URL) {
		if strings.Contains(c.Name, "gomnium") {
			cookie = c
		}
	}
	if cookie == nil {
		t.Fatal("cookie")
	}
	link := request("POST", "/auth/link/oidc", "", true)
	expect(link, 303)
	authorize, e := client.Get(link.Header.Get("Location"))
	if e != nil {
		t.Fatal(e)
	}
	authorize.Body.Close()
	if authorize.StatusCode != 302 {
		t.Fatal("issuer authorization")
	}
	callbackURL := authorize.Header.Get("Location")
	cb, e := client.Get(callbackURL)
	if e != nil {
		t.Fatal(e)
	}
	cb.Body.Close()
	expect(cb, 303)
	// Rotation must invalidate the pre-link token even while the user is enabled.
	staleReq, _ := http.NewRequest("GET", server.URL+"/api/v1/profile", nil)
	staleReq.AddCookie(cookie)
	staleResp, e := http.DefaultClient.Do(staleReq)
	if e != nil {
		t.Fatal(e)
	}
	staleResp.Body.Close()
	expect(staleResp, 401)
	expect(request("GET", "/api/v1/profile", "", false), 200)
	cb, e = client.Get(callbackURL)
	if e != nil {
		t.Fatal(e)
	}
	cb.Body.Close()
	expect(cb, 401)
	key := auth.Key{Provider: "oidc", Issuer: i.Server.URL, Subject: "permanent-subject"}
	u, e := app.Store.Find(context.Background(), key)
	if e != nil || u.ID != "42" {
		t.Fatal("link target", e)
	}
	expect(request("POST", "/auth/logout", "", true), 204)
	expect(request("GET", "/api/v1/profile", "", false), 401)
	// A new OIDC login resolves the linked internal user and syncs changed email.
	i.Claims = map[string]any{"email": "new@example.test", "email_verified": true}
	begin := request("GET", "/auth/oidc/login", "", false)
	expect(begin, 303)
	authorize, e = client.Get(begin.Header.Get("Location"))
	if e != nil {
		t.Fatal(e)
	}
	authorize.Body.Close()
	cb, e = client.Get(authorize.Header.Get("Location"))
	if e != nil {
		t.Fatal(e)
	}
	cb.Body.Close()
	expect(cb, 303)
	if app.Store.Profile(key).Email != "new@example.test" {
		t.Fatal("profile not synchronized")
	}
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			resp, e := client.Get(server.URL + "/api/v1/profile")
			if e != nil {
				t.Error(e)
				return
			}
			resp.Body.Close()
			if resp.StatusCode != 200 {
				t.Error(resp.StatusCode)
			}
		})
	}
	wg.Wait()
	app.Store.Disable("42")
	expect(request("GET", "/api/v1/profile", "", false), 401)
}

type sessions struct {
	record auth.SessionRecord
	err    error
}

func (s sessions) Read(*http.Request) (auth.SessionRecord, error) { return s.record, s.err }
func TestGuardFailsClosed(t *testing.T) {
	store := accounts.New()
	tx, _ := auth.NewMemoryTransactions(2)
	svc, _ := auth.NewService(auth.Options{Store: store, Transactions: tx})
	if _, e := authentication.New(nil, sessions{}); e == nil {
		t.Fatal("nil service")
	}
	if _, e := authentication.New(svc, (*sessions)(nil)); e == nil {
		t.Fatal("typed nil")
	}
	for _, err := range []error{auth.ErrCredentials, auth.ErrUnavailable, auth.ErrInternal, errors.New("secret")} {
		a, _ := authentication.New(svc, sessions{err: err})
		req := httptest.NewRequest("GET", "/secure", nil)
		if _, e := a.Check(req, router.Route{}); !errors.Is(e, router.ErrUnauthenticated) {
			t.Fatal("missing middleware")
		}
		if _, ok := authentication.From(req); ok {
			t.Fatal("context forged")
		}
		r, _ := router.New("stdlib", stdlib.Options{})
		r.Use(a.Middleware)
		r.SetGuard(a)
		r.Handle("GET", "/secure", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("guard bypass") }), router.RouteOptions{Access: router.Secure})
		h, _ := r.Finalize()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		want := 401
		if err != auth.ErrCredentials {
			want = 500
		}
		if w.Code != want {
			t.Fatalf("%v: %d", err, w.Code)
		}
	}
}
