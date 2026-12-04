package rbac

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/alexedwards/scs/v2"
	"github.com/gomnium/gomnium/auth"
	fixture "github.com/gomnium/gomnium/auth/internal/testing/rbacfixture"
	"github.com/gomnium/gomnium/auth/middleware/authentication"
	policy "github.com/gomnium/gomnium/auth/rbac"
	"github.com/gomnium/gomnium/auth/session"
	"github.com/gomnium/gomnium/router"
	"github.com/gomnium/gomnium/router/stdlib"
)

type checker struct {
	mode  atomic.Int32
	calls atomic.Int32
}

func (c *checker) Check(_ context.Context, p auth.Principal, m policy.Match, k []string) (bool, error) {
	c.calls.Add(1)
	if !p.Valid() {
		return false, policy.ErrUnauthenticated
	}
	switch c.mode.Load() {
	case 1:
		return true, errors.New("secret SQL roles")
	case 2:
		return true, policy.ErrUnauthenticated
	case 3:
		return true, policy.ErrDenied
	case 4:
		return false, nil
	case 5:
		return true, errors.Join(policy.ErrUnavailable, policy.ErrUnauthenticated)
	}
	return policy.Allows(m, k, []policy.Permission{{Key: "shipments:read"}}), nil
}
func TestRouterAuthorization(t *testing.T) {
	p, service, accounts := fixture.Principal(t)
	sm, err := session.New(session.Options{Manager: scs.New(), Origin: "https://app.example"})
	must(t, err)
	authenticationAdapter, err := authentication.New(service, sm)
	must(t, err)
	checks := &checker{}
	authorizer, err := policy.New(checks)
	must(t, err)
	if _, err = New(nil); !errors.Is(err, policy.ErrConfiguration) {
		t.Fatal(err)
	}
	a, err := New(authorizer)
	must(t, err)
	r, err := router.New("stdlib", stdlib.Options{})
	must(t, err)
	must(t, r.SetGuard(authenticationAdapter))
	must(t, r.Use(authenticationAdapter.Middleware))
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	must(t, r.POST("/login", session.NoStore(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		must(t, sm.Establish(r.Context(), p))
		w.WriteHeader(204)
	}))))
	must(t, r.GET("/public", handler, router.RouteOptions{Middleware: []router.Middleware{a.Require("shipments:read")}}))
	must(t, r.AddSecureRoute("GET", "/secure", handler, router.RouteOptions{Middleware: []router.Middleware{a.Require("shipments:read")}}))
	g, err := r.SecureGroup("/api")
	must(t, err)
	nested, err := g.Group("/v1")
	must(t, err)
	must(t, nested.GET("/read", handler, router.RouteOptions{Middleware: []router.Middleware{a.Require("shipments:read")}}))
	must(t, nested.POST("/write", handler, router.RouteOptions{Middleware: []router.Middleware{a.Require("shipments:create")}}))
	keys := []string{"shipments:read", "shipments:delete"}
	must(t, nested.GET("/any", handler, router.RouteOptions{Middleware: []router.Middleware{a.RequireAny(keys...)}}))
	keys[0] = "invalid"
	must(t, nested.GET("/all", handler, router.RouteOptions{Middleware: []router.Middleware{a.RequireAll("shipments:read", "shipments:delete")}}))
	must(t, nested.GET("/unknown", handler, router.RouteOptions{Middleware: []router.Middleware{a.Require("unknown:permission")}}))
	must(t, nested.GET("/invalid", handler, router.RouteOptions{Middleware: []router.Middleware{a.Require("INVALID")}}))
	must(t, nested.GET("/empty", handler, router.RouteOptions{Middleware: []router.Middleware{a.RequireAny()}}))
	var missing *Adapter
	must(t, nested.GET("/missing", handler, router.RouteOptions{Middleware: []router.Middleware{missing.Require("shipments:read")}}))
	must(t, nested.GET("/zero", handler, router.RouteOptions{Middleware: []router.Middleware{(&Adapter{}).Require("shipments:read")}}))
	early, err := r.SecureGroup("/early")
	must(t, err)
	must(t, early.Use(a.Require("shipments:read")))
	must(t, early.GET("/read", handler))
	if err = nested.AddPublicRoute("GET", "/downgrade", handler, router.RouteOptions{}); err == nil {
		t.Fatal("secure downgrade allowed")
	}
	finalized, err := r.Finalize()
	must(t, err)
	h := sm.Middleware(finalized)
	request := func(method, path string, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "https://app.example"+path, nil)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		if method == "POST" {
			req.Header.Set("Origin", "https://app.example")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	verify := func(w *httptest.ResponseRecorder, want int) {
		t.Helper()
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Referrer-Policy") != "no-referrer" {
			t.Fatalf("got %d %v want %d: %s", w.Code, w.Header(), want, w.Body.String())
		}
		if strings.Contains(w.Body.String(), "secret") {
			t.Fatal("response leaked")
		}
	}
	verify(request("GET", "/secure", nil), 401)
	login := request("POST", "/login", nil)
	verify(login, 204)
	cookies := login.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatal(cookies)
	}
	cookie := cookies[0]
	for _, tc := range []struct {
		method, path string
		code         int
	}{
		{"GET", "/secure", 204}, {"GET", "/api/v1/read", 204}, {"POST", "/api/v1/write", 403}, {"GET", "/api/v1/any", 204}, {"GET", "/api/v1/all", 403}, {"GET", "/api/v1/unknown", 403}, {"GET", "/api/v1/invalid", 500}, {"GET", "/api/v1/empty", 500}, {"GET", "/api/v1/missing", 500}, {"GET", "/api/v1/zero", 500}, {"GET", "/early/read", 403}, {"GET", "/public", 403},
	} {
		verify(request(tc.method, tc.path, cookie), tc.code)
	}
	for mode, want := range map[int32]int{1: 500, 2: 401, 3: 403, 4: 403, 5: 500} {
		checks.mode.Store(mode)
		verify(request("GET", "/secure", cookie), want)
	}
	checks.mode.Store(0)
	var wg sync.WaitGroup
	for range 32 {
		wg.Go(func() { verify(request("GET", "/api/v1/read", cookie), 204) })
	}
	wg.Wait()
	// Revocation is visible in the same existing browser session, without logout.
	checks.mode.Store(4)
	verify(request("GET", "/secure", cookie), 403)
	checks.mode.Store(0)
	accounts.Disable(p.User().ID)
	verify(request("GET", "/secure", cookie), 401)
	// Attacker-controlled headers and query parameters cannot install Auth state.
	req := httptest.NewRequest("GET", "https://app.example/secure?role=admin", nil)
	req.Header.Set("X-User-ID", p.User().ID)
	req.Header.Set("X-Role", "admin")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	verify(w, 401)
	// Missing authentication, even outside Router, never reaches the next handler.
	w = httptest.NewRecorder()
	a.Require("shipments:read")(handler).ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	verify(w, 401)
}
func TestMismatchedGuardAndNilHandler(t *testing.T) {
	p, service, _ := fixture.Principal(t)
	sessions := sessionRecord{p.Session()}
	aa, err := authentication.New(service, sessions)
	must(t, err)
	c := &checker{}
	az, _ := policy.New(c)
	a, _ := New(az)
	for _, subject := range []string{"other", p.User().ID} {
		r, _ := router.New("stdlib", stdlib.Options{})
		must(t, r.Use(aa.Middleware))
		must(t, r.SetGuard(router.GuardFunc(func(*http.Request, router.Route) (router.Identity, error) {
			return router.Identity{Subject: subject}, nil
		})))
		h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { a.Require("shipments:read")(nil).ServeHTTP(w, r) })
		must(t, r.AddSecureRoute("GET", "/", h, router.RouteOptions{}))
		finalized, e := r.Finalize()
		must(t, e)
		w := httptest.NewRecorder()
		finalized.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
		want := 500
		if subject == "other" {
			want = 403
		}
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	if c.calls.Load() != 0 {
		t.Fatal("invalid configuration reached store")
	}
}

type sessionRecord struct{ record auth.SessionRecord }

func (s sessionRecord) Read(*http.Request) (auth.SessionRecord, error) { return s.record, nil }
func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}

type endpointPolicy struct{ key string }

func (s *endpointPolicy) Check(_ context.Context, _ auth.Principal, mode policy.Match, keys []string) (bool, error) {
	return policy.Allows(mode, keys, []policy.Permission{{Key: s.key}}), nil
}
func TestEndpointGrantByRegisteredMethodAndPath(t *testing.T) {
	p, service, _ := fixture.Principal(t)
	aa, err := authentication.New(service, sessionRecord{p.Session()})
	must(t, err)
	store := &endpointPolicy{}
	authorizer, err := policy.New(store)
	must(t, err)
	adapter, err := New(authorizer)
	must(t, err)
	r, err := router.New("stdlib", stdlib.Options{})
	must(t, err)
	must(t, r.Use(aa.Middleware))
	must(t, r.SetGuard(adapter.EndpointGuard(aa)))
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
	for _, method := range []string{"GET", "POST"} {
		must(t, r.Handle(method, "/api/auth/testing", handler, router.RouteOptions{Access: router.Secure}))
	}
	h, err := r.Finalize()
	must(t, err)
	expect := func(method string, expected int) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, "/api/auth/testing", nil))
		if w.Code != expected {
			t.Fatalf("%s: %d want %d", method, w.Code, expected)
		}
	}
	expect("POST", 403)
	route, err := r.RouteByPattern("POST", "/api/auth/testing")
	must(t, err)
	store.key = route.EndpointPermission()
	expect("POST", 204)
	expect("GET", 403)
	store.key = ""
	expect("POST", 403)
}
