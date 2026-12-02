// Package routertest provides reusable Router provider and policy contract tests.
// It is test support, excluded from production coverage instrumentation.
package routertest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/gomnium/gomnium/router"
)

// Factory constructs a fresh configured Router for each test. Register provider
// factories separately, and test provider-specific options in the provider suite.
type Factory func(*testing.T) *router.Router

// Run verifies provider-neutral matching plus Gomnium grouping, metadata,
// middleware, static-file, security, finalization and concurrent request policy.
// New providers must also test invalid/conflicting patterns and native deviations.
func Run(t *testing.T, factory Factory) {
	t.Helper()
	runHardeningContract(t, factory)
	runSPAContract(t, factory)
	runCORSContract(t, factory)
	t.Run("ExactRootStaticFile", func(t *testing.T) {
		r := factory(t)
		dir := t.TempDir()
		must(t, os.WriteFile(filepath.Join(dir, "index.html"), []byte("root page"), 0600))
		root, err := os.OpenRoot(dir)
		must(t, err)
		defer root.Close()
		must(t, r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
				w.Header().Set("X-Middleware", "yes")
				next.ServeHTTP(w, q)
			})
		}))
		must(t, r.AddPublicFile("/", root, "index.html"))
		must(t, r.AddPublicFile("/index.html", root, "index.html"))
		group, err := r.Group("/frontend")
		must(t, err)
		must(t, group.AddPublicFile("/", root, "index.html"))
		must(t, r.GET("/api", text("api")))
		must(t, r.GET("/health", text("healthy")))
		is(t, r.AddPublicFile("/bad/", root, "index.html"), router.ErrInvalidRoute)
		for _, name := range []string{"../secret", "/etc/passwd", "nested/../../secret", ".env", "nested/../index.html"} {
			is(t, r.AddPublicFile("/bad", root, name), router.ErrInvalidRoute)
		}
		h := final(t, r)
		for _, tc := range []struct {
			method, path, body string
			code               int
		}{
			{"GET", "/", "root page", 200}, {"HEAD", "/", "", 200}, {"GET", "/index.html", "root page", 200},
			{"GET", "/frontend/", "root page", 200}, {"GET", "/frontend/child", "404 page not found\n", 404},
			{"GET", "/api", "api", 200}, {"GET", "/health", "healthy", 200},
			{"GET", "/unrelated", "404 page not found\n", 404}, {"POST", "/", "Method Not Allowed\n", 405},
		} {
			w := request(h, tc.method, tc.path, "")
			equal(t, w.Code, tc.code)
			equal(t, w.Body.String(), tc.body)
			equal(t, w.Header().Get("Location"), "")
			equal(t, w.Header().Get("X-Middleware"), "yes")
			if tc.method == "HEAD" {
				equal(t, w.Header().Get("Content-Length"), "9")
			}
		}
		must(t, os.Remove(filepath.Join(dir, "index.html")))
		equal(t, request(h, "GET", "/", "").Code, 404)
	})
	t.Run("MethodsAndNativeMatching", func(t *testing.T) {
		r := factory(t)
		for _, m := range []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS", "PURGE"} {
			method := m
			must(t, r.Handle(m, "/method", http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { fmt.Fprint(w, method) })))
		}
		must(t, r.GET("/users/{id}", http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { fmt.Fprint(w, q.PathValue("id")) })))
		must(t, r.GET("/users/current", text("static")))
		must(t, r.GET("/files/{path...}", http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { fmt.Fprint(w, q.PathValue("path")) })))
		h := final(t, r)
		for _, m := range []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS", "PURGE"} {
			w := request(h, m, "/method", "")
			equal(t, w.Code, 200)
			equal(t, w.Body.String(), m)
		}
		for _, tc := range []struct{ path, body string }{{"/users/42", "42"}, {"/users/current", "static"}, {"/users/a%2Fb", "a/b"}, {"/files/a/b", "a/b"}, {"/files/a%2Fb", "a/b"}, {"/users/%2e", "."}} {
			w := request(h, "GET", tc.path, "")
			equal(t, w.Code, 200)
			equal(t, w.Body.String(), tc.body)
		}
		equal(t, request(h, "GET", "/missing", "").Code, 404)
		for _, method := range []string{"POST", "OPTIONS", "TRACE", "CONNECT"} {
			w := request(h, method, "/users/1", "")
			equal(t, w.Code, 405)
			equal(t, w.Header().Get("Allow"), "GET, HEAD")
		}
	})
	t.Run("GETHEADAndSubtrees", func(t *testing.T) {
		r := factory(t)
		must(t, r.GET("/tree/", text("subtree")))
		must(t, r.GET("/exact/{$}", text("exact")))
		h := final(t, r)
		equal(t, request(h, "HEAD", "/tree/a", "").Code, 200)
		for _, tc := range []struct {
			path     string
			code     int
			location string
		}{{"/tree", 307, "/tree/"}, {"/tree//a", 307, "/tree/a"}, {"/tree/../tree/a", 307, "/tree/a"}, {"/tree/a/", 200, ""}, {"/exact/", 200, ""}, {"/exact/child", 404, ""}} {
			w := request(h, "GET", tc.path, "")
			equal(t, w.Code, tc.code)
			equal(t, w.Header().Get("Location"), tc.location)
		}
		equal(t, request(h, "POST", "/tree", "").Code, 405)
	})
	t.Run("NestedVersionsNamesAndSnapshots", func(t *testing.T) {
		r := factory(t)
		root, err := r.Group("/")
		must(t, err)
		api, err := root.Group("/api", router.GroupOptions{NamePrefix: "api", Tags: []string{"shared"}})
		must(t, err)
		var seen []string
		must(t, api.Use(record(&seen, "api")))
		tags := []string{"v1"}
		one, err := api.Group("/v1", router.GroupOptions{NamePrefix: "v1", Version: "v1", Tags: tags})
		must(t, err)
		tags[0] = "mutated"
		two, err := api.Group("/v2", router.GroupOptions{NamePrefix: "v2", Version: "v2"})
		must(t, err)
		must(t, one.Use(record(&seen, "v1")))
		deep := one
		for i := 0; i < 12; i++ {
			deep, err = deep.Group("/g")
			must(t, err)
		}
		must(t, deep.GET("/x", text("deep")))
		routeTags := []string{"list"}
		must(t, one.GET("/users", http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
			info, ok := router.RouteInfo(q)
			equal(t, ok, true)
			equal(t, info.Version, "v1")
			equal(t, router.RouteName(q), "api.v1.users.list")
			equal(t, router.RoutePattern(q), "/api/v1/users")
			equal(t, router.IsSecure(q), false)
			info.Tags[0] = "tampered"
			info2, _ := router.RouteInfo(q)
			equal(t, info2.Tags[0], "shared")
		}), router.RouteOptions{Name: "users.list", Tags: routeTags}))
		routeTags[0] = "mutated"
		must(t, two.GET("/users", text("v2"), router.RouteOptions{Name: "users.list"}))
		must(t, one.GET("", text("exact version")))
		must(t, one.GET("/", text("subtree version")))
		h := final(t, r)
		equal(t, request(h, "GET", "/api/v1/users", "").Code, 200)
		if !reflect.DeepEqual(seen, []string{"api", "v1", "/v1", "/api"}) {
			t.Fatal(seen)
		}
		seen = nil
		equal(t, request(h, "GET", "/api/v2/users", "").Body.String(), "v2")
		if !reflect.DeepEqual(seen, []string{"api", "/api"}) {
			t.Fatal(seen)
		}
		equal(t, request(h, "GET", "/api/v1", "").Body.String(), "exact version")
		equal(t, request(h, "GET", "/api/v1/", "").Body.String(), "subtree version")
		equal(t, request(h, "GET", "/api/v1"+strings.Repeat("/g", 12)+"/x", "").Body.String(), "deep")
		list := r.Routes()
		list[1].Tags[0] = "changed"
		info, err := r.RouteByName("api.v1.users.list")
		must(t, err)
		equal(t, strings.Join(info.Tags, ","), "shared,v1,list")
		info.Tags[0] = "changed"
		info, err = r.RouteByPattern("GET", "/api/v1/users")
		must(t, err)
		equal(t, info.Tags[0], "shared")
		_, err = r.RouteByName("missing")
		is(t, err, router.ErrNotFound)
		_, err = r.RouteByPattern("POST", "/api/v1/users")
		is(t, err, router.ErrNotFound)
	})
	t.Run("MiddlewareOrderContextShortCircuit", func(t *testing.T) {
		r := factory(t)
		var seen []string
		must(t, r.Use(record(&seen, "global")))
		a, e := r.Group("/a")
		must(t, e)
		b, e := a.Group("/b")
		must(t, e)
		must(t, a.Use(record(&seen, "a")))
		must(t, b.Use(record(&seen, "b"), func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
				next.ServeHTTP(w, q.WithContext(context.WithValue(q.Context(), contextKey{}, "kept")))
			})
		}))
		must(t, r.SetGuard(router.GuardFunc(func(q *http.Request, info router.Route) (router.Identity, error) {
			seen = append(seen, "guard")
			equal(t, q.Context().Value(contextKey{}), "kept")
			return router.Identity{Subject: "test"}, nil
		})))
		must(t, b.AddSecureRoute("GET", "/x", http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
			seen = append(seen, "handler")
			id, ok := router.IdentityFrom(q)
			equal(t, ok, true)
			equal(t, id.Subject, "test")
		}), router.RouteOptions{Middleware: []router.Middleware{record(&seen, "route")}}))
		must(t, b.GET("/stop", text("never"), router.RouteOptions{Middleware: []router.Middleware{func(http.Handler) http.Handler { return text("short") }}}))
		h := final(t, r)
		request(h, "GET", "/a/b/x", "")
		want := []string{"global", "a", "b", "guard", "route", "handler", "/route", "/b", "/a", "/global"}
		if !reflect.DeepEqual(seen, want) {
			t.Fatalf("%v != %v", seen, want)
		}
		equal(t, request(h, "GET", "/a/b/stop", "").Body.String(), "short")
	})
	t.Run("SecurityRejectingGuardAndInheritance", func(t *testing.T) {
		r := factory(t)
		var called atomic.Int32
		must(t, r.SetGuard(router.GuardFunc(func(q *http.Request, info router.Route) (router.Identity, error) {
			if info.Access != router.Secure {
				t.Error("unresolved policy")
			}
			switch q.Header.Get("Authorization") {
			case "valid":
				return router.Identity{Subject: "reader"}, nil
			case "forbidden":
				return router.Identity{}, fmt.Errorf("wrapped: %w", router.ErrForbidden)
			case "failure":
				return router.Identity{}, errors.New("private token details")
			case "empty":
				return router.Identity{}, nil
			default:
				return router.Identity{}, router.ErrUnauthenticated
			}
		})))
		secure, err := r.SecureGroup("/secure")
		must(t, err)
		child, err := secure.Group("/child", router.GroupOptions{NamePrefix: "child"})
		must(t, err)
		nested, err := child.SecureGroup("/nested")
		must(t, err)
		protected := http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { called.Add(1); fmt.Fprint(w, "protected") })
		must(t, child.GET("/{id}", protected, router.RouteOptions{Middleware: []router.Middleware{func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
				id, ok := router.IdentityFrom(q)
				if !ok || id.Subject == "" {
					t.Error("route middleware before guard")
				}
				next.ServeHTTP(w, q)
			})
		}}}))
		must(t, nested.GET("/{path...}", protected))
		must(t, secure.OPTIONS("/child/{id}", text("preflight"), router.RouteOptions{Access: router.Secure}))
		is(t, secure.AddPublicRoute("GET", "/public", protected, router.RouteOptions{}), router.ErrSecurity)
		_, err = secure.Group("/public", router.GroupOptions{Access: router.Public})
		is(t, err, router.ErrSecurity)
		must(t, r.GET("/public", text("public")))
		h := final(t, r)
		equal(t, request(h, "GET", "/public", "").Body.String(), "public")
		for _, method := range []string{"GET", "HEAD", "OPTIONS"} {
			for _, tc := range []struct {
				token  string
				status int
			}{{"", 401}, {"invalid", 401}, {"forbidden", 403}, {"failure", 500}, {"empty", 500}} {
				w := request(h, method, "/secure/child/1", tc.token)
				equal(t, w.Code, tc.status)
				if strings.Contains(w.Body.String(), "private") {
					t.Fatal("error disclosure")
				}
			}
		}
		for _, p := range []string{"/secure/child/nested/a/b", "/secure/child/nested/a%2Fb"} {
			equal(t, request(h, "GET", p, "").Code, 401)
		}
		equal(t, request(h, "GET", "/secure/child/nested", "").Code, 401)
		equal(t, request(h, "GET", "/secure/child/nested/", "").Code, 401)
		equal(t, called.Load(), int32(0))
		equal(t, request(h, "GET", "/secure/child/1", "valid").Body.String(), "protected")
		equal(t, request(h, "HEAD", "/secure/child/1", "valid").Code, 200)
		equal(t, request(h, "OPTIONS", "/secure/child/1", "valid").Body.String(), "preflight")
		equal(t, called.Load(), int32(2))
	})
	t.Run("MissingGuardAndHEADOverride", func(t *testing.T) {
		r := factory(t)
		must(t, r.AddSecureRoute("GET", "/x", text("secret"), router.RouteOptions{}))
		h, err := r.Finalize()
		is(t, err, router.ErrSecurity)
		if h != nil {
			t.Fatal("partially compiled")
		}
		is(t, r.HEAD("/x", text("public")), router.ErrSecurity)
		must(t, r.SetGuard(router.GuardFunc(func(*http.Request, router.Route) (router.Identity, error) {
			return router.Identity{}, router.ErrUnauthenticated
		})))
		must(t, r.HEAD("/x", text("secure"), router.RouteOptions{Access: router.Secure}))
		equal(t, request(final(t, r), "HEAD", "/x", "").Code, 401)
		another := factory(t)
		must(t, another.HEAD("/x", text("public")))
		is(t, another.AddSecureRoute("GET", "/x", text("secret"), router.RouteOptions{}), router.ErrSecurity)
	})
	t.Run("PatternErrorsAtomicCompilation", func(t *testing.T) {
		for _, paths := range [][]string{{"/bad/{"}, {"/bad/{x}/{x}"}, {"/bad/{path...}/x"}, {"/a/{x}", "/{x}/b"}, {"/x/{a}", "/x/{b}"}} {
			r := factory(t)
			for _, p := range paths {
				must(t, r.GET(p, text("must not publish")))
			}
			h, err := r.Finalize()
			if err == nil || h != nil {
				t.Fatalf("invalid compile: %v %v", h, err)
			}
			// Failed attempt leaves configuration unfrozen, without a served handler.
			must(t, r.Use(func(h http.Handler) http.Handler { return h }))
		}
		r := factory(t)
		must(t, r.GET("/x", text("x"), router.RouteOptions{Name: "x"}))
		is(t, r.GET("/x", text("duplicate")), router.ErrConflict)
		is(t, r.POST("/y", text("duplicate name"), router.RouteOptions{Name: "x"}), router.ErrConflict)
	})
	t.Run("ValidationAndFreeze", func(t *testing.T) {
		r := factory(t)
		for _, p := range []string{"relative", "/api/", "/a//b", "/a/../b", "/%2e", "/a?b", "/a#b", "/a\\b", "/{x}", "/%2f", "/a b"} {
			_, err := r.Group(p)
			is(t, err, router.ErrInvalidRoute)
		}
		for _, p := range []string{"relative", "/a//b", "/a/../b", "/%zz", "/a?b", "/a#b", "/a\\b", "/a\nb"} {
			is(t, r.GET(p, text("bad")), router.ErrInvalidRoute)
		}
		for _, m := range []string{"", "get", "TRACE", "CONNECT", "GET POST", "M(ETHOD"} {
			is(t, r.Handle(m, "/x", text("bad")), router.ErrInvalidRoute)
		}
		is(t, r.Use(nil), router.ErrInvalidRoute)
		is(t, r.GET("/nil", nil), router.ErrInvalidRoute)
		is(t, r.GET("/nil", http.HandlerFunc(nil)), router.ErrInvalidRoute)
		is(t, r.GET("/x", text("x"), router.RouteOptions{Middleware: []router.Middleware{nil}}), router.ErrInvalidRoute)
		must(t, r.GET("/x", text("x")))
		h := final(t, r)
		is(t, r.GET("/y", text("y")), router.ErrFinalized)
		is(t, r.Use(func(h http.Handler) http.Handler { return h }), router.ErrFinalized)
		_, err := r.Group("/new")
		is(t, err, router.ErrFinalized)
		is(t, r.SetGuard(router.GuardFunc(nil)), router.ErrFinalized)
		is(t, r.SetNotFound(text("404")), router.ErrFinalized)
		is(t, r.SetErrorHandler(nil), router.ErrFinalized)
		h2, err := r.Finalize()
		must(t, err)
		equal(t, request(h2, "GET", "/x", "").Body.String(), request(h, "GET", "/x", "").Body.String())
	})
	t.Run("CustomErrorsAndPrecedence", func(t *testing.T) {
		r := factory(t)
		must(t, r.SetNotFound(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { w.WriteHeader(404); fmt.Fprint(w, "custom missing") })))
		must(t, r.SetErrorHandler(func(w http.ResponseWriter, q *http.Request, status int) {
			w.WriteHeader(status)
			fmt.Fprint(w, "safe rejection")
		}))
		must(t, r.SetGuard(router.GuardFunc(func(*http.Request, router.Route) (router.Identity, error) {
			return router.Identity{}, router.ErrUnauthenticated
		})))
		must(t, r.GET("/users/{id}", text("public parameter")))
		must(t, r.AddSecureRoute("GET", "/users/admin", text("secret"), router.RouteOptions{}))
		h := final(t, r)
		equal(t, request(h, "GET", "/none", "").Body.String(), "custom missing")
		equal(t, request(h, "POST", "/users/admin", "").Code, 405)
		equal(t, request(h, "GET", "/users/admin", "").Body.String(), "safe rejection")
		equal(t, request(h, "GET", "/users/one", "").Body.String(), "public parameter")
	})
	t.Run("StaticFiles", func(t *testing.T) {
		directory := t.TempDir()
		must(t, os.WriteFile(filepath.Join(directory, "hello.txt"), []byte("hello"), 0600))
		must(t, os.WriteFile(filepath.Join(directory, ".env"), []byte("secret"), 0600))
		must(t, os.Mkdir(filepath.Join(directory, "sub"), 0700))
		must(t, os.WriteFile(filepath.Join(directory, "sub", "index.html"), []byte("index"), 0600))
		outside := t.TempDir()
		must(t, os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret"), 0600))
		must(t, os.Symlink(outside, filepath.Join(directory, "escape")))
		must(t, os.Symlink(".env", filepath.Join(directory, "alias.txt")))
		root, err := os.OpenRoot(directory)
		must(t, err)
		t.Cleanup(func() { root.Close() })
		r := factory(t)
		must(t, r.AddPublicFile("/hello", root, "hello.txt"))
		must(t, r.AddPublicDir("/assets", root))
		must(t, r.SetFavicon(root, "hello.txt"))
		is(t, r.AddPublicDir("/", root), router.ErrInvalidRoute)
		is(t, r.AddPublicDir("/bad/", root), router.ErrInvalidRoute)
		is(t, r.AddPublicFile("/hidden", root, ".env"), router.ErrInvalidRoute)
		is(t, r.AddPublicFile("/missing", root, "absent"), router.ErrInvalidRoute)
		h := final(t, r)
		w := request(h, "GET", "/hello", "")
		equal(t, w.Body.String(), "hello")
		if !strings.HasPrefix(w.Header().Get("Content-Type"), "text/plain") {
			t.Fatal(w.Header())
		}
		equal(t, request(h, "HEAD", "/hello", "").Body.Len(), 0)
		equal(t, request(h, "GET", "/favicon.ico", "").Body.String(), "hello")
		equal(t, request(h, "GET", "/assets/hello.txt", "").Body.String(), "hello")
		equal(t, request(h, "GET", "/assets/sub/index.html", "").Body.String(), "index")
		for _, p := range []string{"/assets/", "/assets/sub/", "/assets/.env", "/assets/.git/config", "/assets/missing", "/assets/escape/secret.txt", "/assets/alias.txt", "/assets/%2e%2e/secret.txt", "/assets/sub%2f..%2f.env", "/assets/sub%5c..%5c.env"} {
			w := request(h, "GET", p, "")
			equal(t, w.Code, 404)
			if strings.Contains(w.Body.String(), "secret") {
				t.Fatal("static escape")
			}
		}
		// Literal dot segments are redirected natively; no static content is served.
		equal(t, request(h, "GET", "/assets/../secret.txt", "").Code, 307)
		// Router leaves disk-root ownership with its creator.
		f, err := root.Open("hello.txt")
		must(t, err)
		f.Close()
	})
	t.Run("ConcurrentFinalizeRequestsAndInspection", func(t *testing.T) {
		r := factory(t)
		must(t, r.GET("/public", text("public"), router.RouteOptions{Name: "public"}))
		must(t, r.SetGuard(router.GuardFunc(func(*http.Request, router.Route) (router.Identity, error) {
			return router.Identity{Subject: "parallel"}, nil
		})))
		must(t, r.AddSecureRoute("GET", "/secure", text("secure"), router.RouteOptions{Name: "secure"}))
		other := factory(t)
		must(t, other.GET("/other", text("independent")))
		oh := final(t, other)
		var wg sync.WaitGroup
		for i := 0; i < 16; i++ {
			wg.Go(func() {
				h, err := r.Finalize()
				if err != nil {
					t.Error(err)
					return
				}
				for j := 0; j < 20; j++ {
					for _, p := range []string{"/public", "/secure"} {
						if request(h, "GET", p, "").Code != 200 {
							t.Error("parallel request")
						}
					}
					r.Routes()
					r.RouteByName("secure")
					r.RouteByPattern("GET", "/public")
				}
			})
		}
		wg.Wait()
		equal(t, request(oh, "GET", "/public", "").Code, 404)
	})
}

type contextKey struct{}

func text(s string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, s) })
}
func record(events *[]string, label string) router.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			*events = append(*events, label)
			next.ServeHTTP(w, r)
			*events = append(*events, "/"+label)
		})
	}
}
func request(h http.Handler, method, path, credential string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(method, path, nil)
	r.Header.Set("Authorization", credential)
	h.ServeHTTP(w, r)
	return w
}
func final(t *testing.T, r *router.Router) http.Handler {
	t.Helper()
	h, err := r.Finalize()
	must(t, err)
	return h
}
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func is(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("got %v, want %v", err, want)
	}
}
func equal[T comparable](t *testing.T, got, want T) {
	t.Helper()
	if got != want {
		t.Fatalf("got %v, want %v", got, want)
	}
}
