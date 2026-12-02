package stdlib_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gomnium/gomnium/router"
	"github.com/gomnium/gomnium/router/stdlib"
)

type benchmarkWriter struct{ header http.Header }

func (w *benchmarkWriter) Header() http.Header       { return w.header }
func (*benchmarkWriter) WriteHeader(int)             {}
func (*benchmarkWriter) Write(p []byte) (int, error) { return len(p), nil }

func BenchmarkRouting(b *testing.B) {
	noOp := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	identityMW := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { next.ServeHTTP(w, r) })
	}
	for _, kind := range []string{"NativeStatic", "NativeParameter", "Static", "Parameterized", "Public", "Secure", "SingleMiddleware", "ThreeNestedGroups", "Metadata"} {
		b.Run(kind, func(b *testing.B) {
			pattern, url := "/users", "/users"
			if kind == "NativeParameter" || kind == "Parameterized" {
				pattern, url = "/users/{id}", "/users/42"
			}
			var h http.Handler
			if kind == "NativeStatic" || kind == "NativeParameter" {
				mux := http.NewServeMux()
				mux.Handle("GET "+pattern, noOp)
				h = mux
			} else {
				r, err := router.New("stdlib", stdlib.Options{})
				if err != nil {
					b.Fatal(err)
				}
				var routeErr error
				switch kind {
				case "Secure":
					err = r.SetGuard(router.GuardFunc(func(*http.Request, router.Route) (router.Identity, error) {
						return router.Identity{Subject: "bench"}, nil
					}))
					routeErr = r.AddSecureRoute("GET", pattern, noOp, router.RouteOptions{})
				case "SingleMiddleware":
					err = r.Use(identityMW)
					routeErr = r.GET(pattern, noOp)
				case "ThreeNestedGroups":
					var a, c, d *router.Group
					a, err = r.Group("/a")
					if err == nil {
						c, err = a.Group("/b")
					}
					if err == nil {
						d, err = c.Group("/c")
					}
					if err == nil {
						err = a.Use(identityMW)
					}
					if err == nil {
						err = c.Use(identityMW)
					}
					if err == nil {
						err = d.Use(identityMW)
					}
					if err == nil {
						routeErr = d.GET(pattern, noOp)
					}
					url = "/a/b/c/users"
				case "Metadata":
					routeErr = r.GET(pattern, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
						_ = router.RouteName(q)
						_ = router.RoutePattern(q)
						_ = router.IsSecure(q)
					}), router.RouteOptions{Name: "users.list"})
				default:
					routeErr = r.GET(pattern, noOp)
				}
				if err != nil || routeErr != nil {
					b.Fatalf("%v %v", err, routeErr)
				}
				h, err = r.Finalize()
				if err != nil {
					b.Fatal(err)
				}
			}
			q := httptest.NewRequest("GET", url, nil)
			w := &benchmarkWriter{header: make(http.Header)}
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				h.ServeHTTP(w, q)
			}
		})
	}
}

func FuzzPatterns(f *testing.F) {
	for _, path := range []string{"/", "/{$}", "/users/{id}", "/files/{path...}", "/bad/{", "/%2f", "/a//b"} {
		f.Add(path)
	}
	f.Fuzz(func(t *testing.T, path string) {
		r, err := router.New("stdlib", stdlib.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if r.GET(path, http.NotFoundHandler()) == nil {
			r.Finalize()
		}
	})
}
