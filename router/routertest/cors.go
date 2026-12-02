package routertest

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/gomnium/gomnium/router"
	"github.com/gomnium/gomnium/router/middleware/cors"
)

func runCORSContract(t *testing.T, factory Factory) {
	const origin = "https://frontend.example:8443"
	for _, placement := range []string{"global", "group", "nested"} {
		t.Run("CORS/"+placement, func(t *testing.T) {
			r := factory(t)
			var guards, applications, routeMiddleware, ordinary, misses atomic.Int32
			must(t, r.Use(func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
					w.Header().Set("Vary", "Accept-Encoding")
					w.Header().Set("X-Correlation", "trace")
					next.ServeHTTP(w, q)
				})
			}))
			must(t, r.SetGuard(router.GuardFunc(func(q *http.Request, _ router.Route) (router.Identity, error) {
				guards.Add(1)
				if q.Header.Get("Authorization") != "valid" {
					return router.Identity{}, router.ErrUnauthenticated
				}
				return router.Identity{Subject: "user"}, nil
			})))
			must(t, r.SetSPAFallback(router.SPAOptions{FS: fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("SPA shell")}}}))
			must(t, r.SetNotFound(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { misses.Add(1); http.Error(w, "custom missing", 404) })))
			mw, err := cors.New(cors.Options{AllowedOrigins: []string{origin}, AllowedMethods: []string{"GET", "HEAD", "POST", "PUT", "PATCH", "OPTIONS"}, AllowedHeaders: []string{"Authorization", "Content-Type", "X-Request-ID"}, ExposedHeaders: []string{"X-Trace", "ETag"}, AllowCredentials: true, MaxAge: 10 * time.Minute})
			must(t, err)
			api, err := r.Group("/api")
			must(t, err)
			v1, err := api.Group("/v1")
			must(t, err)
			target, err := v1.Group("/users")
			must(t, err)
			switch placement {
			case "global":
				must(t, r.Use(mw))
			case "group":
				must(t, api.Use(mw))
			case "nested":
				must(t, target.Use(mw))
			}
			must(t, target.Use(func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
					if q.Method == "OPTIONS" {
						info, ok := router.RouteInfo(q)
						if !ok || info.Pattern == "" {
							t.Error("preflight metadata missing")
						}
						if q.Header.Get("Access-Control-Request-Method") == "GET" && strings.HasSuffix(q.URL.Path, "/private/id") {
							if q.PathValue("id") != "private/id" {
								t.Error("preflight wildcard missing")
							}
						}
					}
					next.ServeHTTP(w, q)
				})
			}))
			protected := http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
				applications.Add(1)
				if _, ok := router.IdentityFrom(q); !ok {
					t.Error("guard bypass")
				}
				fmt.Fprint(w, "protected")
			})
			routeMW := func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
					routeMiddleware.Add(1)
					if _, ok := router.IdentityFrom(q); !ok {
						t.Error("route middleware before guard")
					}
					next.ServeHTTP(w, q)
				})
			}
			for _, method := range []string{"GET", "PUT", "PATCH", "DELETE"} {
				must(t, target.AddSecureRoute(method, "/{id}", protected, router.RouteOptions{Middleware: []router.Middleware{routeMW}}))
			}
			must(t, target.AddSecureRoute("POST", "", protected, router.RouteOptions{Middleware: []router.Middleware{routeMW}}))
			must(t, target.GET("/public", text("public")))
			must(t, target.OPTIONS("/ordinary", http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
				ordinary.Add(1)
				w.Header().Set("Access-Control-Allow-Origin", "*")
				fmt.Fprint(w, "ordinary OPTIONS")
			})))
			must(t, target.AddSecureRoute("GET", "/nested/tree/", protected, router.RouteOptions{}))
			h := final(t, r)
			for _, method := range []string{"GET", "HEAD", "POST", "PUT", "PATCH", "OPTIONS"} {
				path := "/api/v1/users/private%2Fid"
				if method == "POST" {
					path = "/api/v1/users"
				}
				if method == "OPTIONS" {
					path = "/api/v1/users/ordinary"
				}
				before := guards.Load()
				beforeApp := applications.Load()
				w := corsRequest(h, "OPTIONS", path, origin, method, "x-request-id, Authorization, content-type, authorization", "")
				equal(t, w.Code, 204)
				equal(t, w.Body.Len(), 0)
				equal(t, w.Header().Get("Access-Control-Allow-Origin"), origin)
				equal(t, w.Header().Get("Access-Control-Allow-Credentials"), "true")
				equal(t, w.Header().Get("Access-Control-Allow-Methods"), method)
				equal(t, w.Header().Get("Access-Control-Allow-Headers"), "Authorization, Content-Type, X-Request-Id")
				equal(t, w.Header().Get("Access-Control-Max-Age"), "600")
				equal(t, len(w.Header().Values("Access-Control-Allow-Origin")), 1)
				equal(t, w.Header().Get("Access-Control-Expose-Headers"), "")
				equal(t, guards.Load(), before)
				equal(t, applications.Load(), beforeApp)
				equal(t, routeMiddleware.Load(), int32(0))
				equal(t, ordinary.Load(), int32(0))
				checkVary(t, w.Header(), "Accept-Encoding", "Origin", "Access-Control-Request-Method", "Access-Control-Request-Headers")
			}
			for _, tc := range []struct {
				origin, method, headers, path string
				status                        int
			}{
				{"https://evil.example", "GET", "", "/api/v1/users/42", 403},
				{"https://frontend.example:8444", "GET", "", "/api/v1/users/42", 403},
				{"https://frontend.example:8443.evil.example", "GET", "", "/api/v1/users/42", 400},
				{"null", "GET", "", "/api/v1/users/42", 400},
				{origin, "DELETE", "", "/api/v1/users/42", 403},
				{origin, "GET", "X-Forbidden", "/api/v1/users/42", 403},
				{origin, "get", "", "/api/v1/users/42", 400},
				{origin, "GET", "bad header", "/api/v1/users/42", 400},
				{origin, "GET", "Authorization,", "/api/v1/users/42", 400},
				{origin, "GET", "", "/api/v1/users/unknown/deeper", 404},
				{origin, "POST", "", "/api/v1/users/public", 405},
				{origin, "GET", "", "/dashboard", 404},
				{origin, "GET", "", "/api/v1/users/nested/tree", 307},
			} {
				w := corsRequest(h, "OPTIONS", tc.path, tc.origin, tc.method, tc.headers, "")
				equal(t, w.Code, tc.status)
				noCORSGrant(t, w.Header())
				if tc.status == 405 {
					equal(t, w.Header().Get("Allow"), "DELETE, GET, HEAD, PATCH, PUT")
				}
				if tc.status == 307 {
					equal(t, w.Header().Get("Location"), "/api/v1/users/nested/tree/")
				}
				if strings.Contains(w.Body.String(), "SPA shell") {
					t.Fatal("preflight reached SPA")
				}
			}
			equal(t, misses.Load(), int32(0))
			// Ordinary OPTIONS keeps its actual route and status, with no CORS grant.
			w := corsRequest(h, "OPTIONS", "/api/v1/users/ordinary", origin, "", "", "")
			equal(t, w.Code, 200)
			equal(t, w.Body.String(), "ordinary OPTIONS")
			noCORSGrant(t, w.Header())
			equal(t, ordinary.Load(), int32(1))
			w = corsRequest(h, "OPTIONS", "/api/v1/users/42", "", "GET", "", "")
			equal(t, w.Code, 405)
			noCORSGrant(t, w.Header())
			// Preflight success conveys no identity to an actual request.
			w = corsRequest(h, "GET", "/api/v1/users/42", origin, "", "", "")
			equal(t, w.Code, 401)
			equal(t, w.Header().Get("Access-Control-Allow-Origin"), origin)
			equal(t, w.Header().Get("Access-Control-Expose-Headers"), "Etag, X-Trace")
			equal(t, applications.Load(), int32(0))
			equal(t, routeMiddleware.Load(), int32(0))
			for _, method := range []string{"GET", "HEAD", "POST", "PUT", "PATCH"} {
				path := "/api/v1/users/42"
				if method == "POST" {
					path = "/api/v1/users"
				}
				w = corsRequest(h, method, path, origin, "", "", "valid")
				equal(t, w.Code, 200)
				equal(t, w.Header().Get("Access-Control-Allow-Origin"), origin)
				equal(t, w.Header().Get("Access-Control-Allow-Methods"), "")
				equal(t, w.Header().Get("Access-Control-Max-Age"), "")
			}
			w = corsRequest(h, "DELETE", "/api/v1/users/42", origin, "", "", "valid")
			equal(t, w.Code, 403)
			noCORSGrant(t, w.Header())
			w = corsRequest(h, "GET", "/api/v1/users/42", "https://evil.example", "", "", "valid")
			equal(t, w.Code, 403)
			noCORSGrant(t, w.Header())
			w = corsRequest(h, "GET", "/api/v1/users/42", "", "", "", "")
			equal(t, w.Code, 401)
			noCORSGrant(t, w.Header())
			w = corsRequest(h, "GET", "/api/v1/users/public", origin, "", "", "")
			equal(t, w.Body.String(), "public")
			equal(t, w.Header().Get("Access-Control-Allow-Origin"), origin)
			var wg sync.WaitGroup
			for i := 0; i < 8; i++ {
				wg.Go(func() {
					for j := 0; j < 20; j++ {
						if corsRequest(h, "OPTIONS", "/api/v1/users/42", origin, "GET", "Authorization", "").Code != 204 {
							t.Error("parallel preflight")
						}
						if corsRequest(h, "GET", "/api/v1/users/42", origin, "", "", "valid").Code != 200 {
							t.Error("parallel actual")
						}
						if corsRequest(h, "GET", "/api/v1/users/42", origin, "", "", "").Code != 401 {
							t.Error("parallel guard")
						}
					}
				})
			}
			wg.Wait()
		})
	}
	t.Run("CORS/VersionAndPolicyIntersection", func(t *testing.T) {
		r := factory(t)
		parent, err := cors.New(cors.Options{AllowedOrigins: []string{"https://one.example", "https://two.example"}, AllowedHeaders: []string{"Authorization", "X-Extra"}, ExposedHeaders: []string{"X-One", "X-Two"}, AllowCredentials: true, MaxAge: time.Hour})
		must(t, err)
		must(t, r.Use(parent))
		api, err := r.Group("/api")
		must(t, err)
		for _, version := range []string{"one", "two"} {
			group, e := api.Group("/" + version)
			must(t, e)
			child, e := cors.New(cors.Options{AllowedOrigins: []string{"https://" + version + ".example"}, AllowedHeaders: []string{"Authorization"}, ExposedHeaders: []string{"X-One"}, MaxAge: time.Minute})
			must(t, e)
			must(t, group.Use(child))
			must(t, group.GET("/users", text(version)))
		}
		h := final(t, r)
		for _, version := range []string{"one", "two"} {
			origin := "https://" + version + ".example"
			w := corsRequest(h, "OPTIONS", "/api/"+version+"/users", origin, "GET", "Authorization", "")
			equal(t, w.Code, 204)
			equal(t, w.Header().Get("Access-Control-Max-Age"), "60")
			equal(t, w.Header().Get("Access-Control-Allow-Credentials"), "")
			w = corsRequest(h, "GET", "/api/"+version+"/users", origin, "", "", "")
			equal(t, w.Body.String(), version)
			equal(t, w.Header().Get("Access-Control-Expose-Headers"), "X-One")
			equal(t, w.Header().Get("Access-Control-Allow-Credentials"), "")
			equal(t, len(w.Header().Values("Access-Control-Allow-Origin")), 1)
			w = corsRequest(h, "OPTIONS", "/api/"+version+"/users", origin, "GET", "X-Extra", "")
			equal(t, w.Code, 403)
			noCORSGrant(t, w.Header())
		}
		w := corsRequest(h, "OPTIONS", "/api/one/users", "https://two.example", "GET", "", "")
		equal(t, w.Code, 403)
		noCORSGrant(t, w.Header())
	})
}

func corsRequest(h http.Handler, method, path, origin, requestedMethod, headers, credential string) *httptest.ResponseRecorder {
	q := httptest.NewRequest(method, path, nil)
	if origin != "" {
		q.Header.Set("Origin", origin)
	}
	if requestedMethod != "" {
		q.Header.Set("Access-Control-Request-Method", requestedMethod)
	}
	if headers != "" {
		q.Header.Set("Access-Control-Request-Headers", headers)
	}
	q.Header.Set("Authorization", credential)
	q.Header.Set("Accept", "text/html")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, q)
	return w
}
func noCORSGrant(t *testing.T, h http.Header) {
	t.Helper()
	for key := range h {
		if strings.HasPrefix(strings.ToLower(key), "access-control-") {
			t.Fatal("unexpected CORS grant", h)
		}
	}
}
func checkVary(t *testing.T, h http.Header, wanted ...string) {
	t.Helper()
	counts := map[string]int{}
	for _, line := range h.Values("Vary") {
		for _, value := range strings.Split(line, ",") {
			counts[strings.ToLower(strings.TrimSpace(value))]++
		}
	}
	for _, key := range wanted {
		if counts[strings.ToLower(key)] != 1 {
			t.Fatalf("Vary %s: %v", key, h.Values("Vary"))
		}
	}
}
