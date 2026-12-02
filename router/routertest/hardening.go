package routertest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/gomnium/gomnium/router"
)

func runHardeningContract(t *testing.T, factory Factory) {
	t.Run("GETHEADPolicy", func(t *testing.T) {
		cases := []struct {
			name, get, head string
			overlap         bool
		}{
			{"parameter-static", "/users/{id}", "/users/admin", true},
			{"static-parameter", "/users/admin", "/users/{id}", true},
			{"wildcard-names", "/users/{id}", "/users/{name}", true},
			{"subtree-names", "/files/{path...}", "/files/{rest...}", true},
			{"subtree-alias", "/files/", "/files/{rest...}", true},
			{"subtree-static", "/users/", "/users/admin", true},
			{"static-subtree", "/users/admin", "/users/", true},
			{"exact-slash-subtree", "/users/{$}", "/users/", true},
			{"subtree-exact-slash", "/users/", "/users/{$}", true},
			{"multi-single", "/files/{rest...}", "/files/{id}", true},
			{"crossing-wildcards", "/{first}/admin", "/users/{second}", true},
			{"escaped-literal", "/users/admin", "/users/%61dmin", true},
			{"root-subtree", "/", "/health", true},
			{"root-exact", "/{$}", "/", true},
			{"public-health", "/users/{id}", "/health", false},
			{"siblings", "/users/", "/accounts/", false},
			{"exact-before-subtree", "/users", "/users/", false},
			{"exact-slash-static", "/users/{$}", "/users/admin", false},
			{"parameter-exact-slash", "/users/{id}", "/users/{$}", false},
			{"escaped-separator", "/literal/a%2Fb", "/literal/a/b", false},
		}
		for _, tc := range cases {
			for _, headFirst := range []bool{false, true} {
				for _, nested := range []bool{false, true} {
					t.Run(fmt.Sprintf("%s/headFirst=%t/nested=%t", tc.name, headFirst, nested), func(t *testing.T) {
						r := factory(t)
						must(t, r.SetGuard(router.GuardFunc(func(*http.Request, router.Route) (router.Identity, error) {
							return router.Identity{}, router.ErrUnauthenticated
						})))
						public, err := r.Group("")
						must(t, err)
						if nested {
							api, e := public.Group("/api")
							must(t, e)
							public, err = api.Group("/v1")
							must(t, err)
						}
						secure, err := public.SecureGroup("")
						must(t, err)
						get := func() error { return secure.GET(tc.get, text("protected")) }
						head := func() error { return public.HEAD(tc.head, text("public")) }
						first, second := get, head
						if headFirst {
							first, second = head, get
						}
						must(t, first())
						err = second()
						if tc.overlap {
							is(t, err, router.ErrSecurity)
							equal(t, len(r.Routes()), 1) // rejected registration must leave no partial state
							return
						}
						must(t, err)
						h := final(t, r)
						// Concrete disjoint Public HEAD endpoints remain usable without credentials.
						if tc.name == "public-health" {
							path := "/health"
							if nested {
								path = "/api/v1/health"
							}
							equal(t, request(h, "HEAD", path, "").Code, 200)
						}
					})
				}
			}
		}
	})
	t.Run("GlobalAndGroupRequestLog", func(t *testing.T) {
		for _, custom := range []bool{false, true} {
			t.Run(fmt.Sprintf("customNotFound=%t", custom), func(t *testing.T) {
				var output bytes.Buffer
				log := slog.New(slog.NewJSONHandler(&output, nil))
				r := factory(t)
				must(t, r.Use(router.RequestLog(log.With("scope", "global"))))
				must(t, r.Use(func(next http.Handler) http.Handler {
					return http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
						if q.Header.Get("X-Test-Stop") != "" {
							w.WriteHeader(418)
							return
						}
						next.ServeHTTP(w, q)
					})
				}))
				var misses atomic.Int32
				if custom {
					must(t, r.SetNotFound(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
						misses.Add(1)
						w.WriteHeader(404)
						fmt.Fprint(w, "custom missing")
					})))
				}
				must(t, r.SetGuard(router.GuardFunc(func(*http.Request, router.Route) (router.Identity, error) {
					return router.Identity{}, router.ErrUnauthenticated
				})))
				api, err := r.Group("/api")
				must(t, err)
				must(t, api.Use(router.RequestLog(log.With("scope", "group"))))
				must(t, api.GET("/users/{id}", http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
					if q.PathValue("id") != "private/id" {
						t.Error("PathValue lost", q.PathValue("id"))
					}
					equal(t, router.RouteName(q), "users.get")
					w.WriteHeader(201)
					fmt.Fprint(w, "ok")
				}), router.RouteOptions{Name: "users.get"}))
				must(t, api.GET("/tree/", text("tree")))
				must(t, api.GET("/app404", http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { w.WriteHeader(404); fmt.Fprint(w, "application missing") }), router.RouteOptions{Name: "app404"}))
				must(t, api.AddSecureRoute("GET", "/private/{id}", text("never"), router.RouteOptions{Name: "private.get"}))
				h := final(t, r)
				cases := []struct {
					method, path  string
					status        int
					name, pattern string
				}{
					{"GET", "/api/users/private%2Fid?token=credential-secret", 201, "users.get", "/api/users/{id}"},
					{"HEAD", "/api/users/private%2Fid", 201, "users.get", "/api/users/{id}"},
					{"POST", "/api/users/private%2Fid", 405, "", ""},
					{"GET", "/missing-sensitive-url", 404, "", ""},
					{"GET", "/api/tree", 307, "", ""},
					{"GET", "/api//users/private%2Fid", 307, "", ""},
					{"GET", "/api/app404", 404, "app404", "/api/app404"},
					{"GET", "/api/private/private-id", 401, "private.get", "/api/private/{id}"},
					{"OPTIONS", "/api/private/private-id", 405, "", ""},
				}
				for _, tc := range cases {
					output.Reset()
					w := request(h, tc.method, tc.path, "credential-secret")
					equal(t, w.Code, tc.status)
					if tc.status == 405 {
						equal(t, w.Header().Get("Allow"), "GET, HEAD")
					}
					if tc.pattern == "/api/app404" {
						equal(t, w.Body.String(), "application missing")
					}
					logs := decodeLogs(t, output.Bytes())
					want := 1
					if tc.pattern != "" {
						want = 2
					}
					equal(t, len(logs), want)
					for _, entry := range logs {
						equal(t, entry["route_name"], any(tc.name))
						equal(t, entry["route_pattern"], any(tc.pattern))
						equal(t, entry["status"], any(float64(tc.status)))
						if entry["duration"].(float64) < 0 {
							t.Fatal("negative duration")
						}
						equal(t, entry["response_bytes"], any(float64(w.Body.Len())))
					}
					for _, secret := range []string{"credential-secret", "private/id", "private-id", "missing-sensitive-url"} {
						if strings.Contains(output.String(), secret) {
							t.Fatal("request data leaked", output.String())
						}
					}
				}
				if custom {
					equal(t, misses.Load(), int32(1))
				}
				output.Reset()
				q := httptest.NewRequest("GET", "/api/users/private%2Fid", nil)
				q.Header.Set("X-Test-Stop", "yes")
				w := httptest.NewRecorder()
				h.ServeHTTP(w, q)
				logs := decodeLogs(t, output.Bytes())
				equal(t, len(logs), 1)
				equal(t, logs[0]["route_pattern"], any(""))
				equal(t, w.Code, 418)
				// Reusing the caller's unmodified request must not retain a previous match.
				q.Header.Del("X-Test-Stop")
				output.Reset()
				h.ServeHTTP(httptest.NewRecorder(), q)
				logs = decodeLogs(t, output.Bytes())
				equal(t, len(logs), 2)
				equal(t, logs[1]["route_name"], any("users.get"))
				q.URL.Path = "/absent"
				q.URL.RawPath = ""
				output.Reset()
				h.ServeHTTP(httptest.NewRecorder(), q)
				logs = decodeLogs(t, output.Bytes())
				equal(t, len(logs), 1)
				equal(t, logs[0]["route_pattern"], any(""))
				output.Reset()
				var wg sync.WaitGroup
				for i := 0; i < 16; i++ {
					wg.Go(func() {
						for j := 0; j < 20; j++ {
							w := request(h, "GET", "/api/users/private%2Fid", "")
							if w.Code != 201 {
								t.Error("parallel status", w.Code)
							}
							request(h, "GET", "/api/private/private-id", "")
						}
					})
				}
				wg.Wait()
				logs = decodeLogs(t, output.Bytes())
				equal(t, len(logs), 1280)
				for _, entry := range logs {
					pattern := entry["route_pattern"]
					if pattern != "/api/users/{id}" && pattern != "/api/private/{id}" {
						t.Fatal("cross-request metadata", entry)
					}
					if pattern == "/api/users/{id}" {
						equal(t, entry["route_name"], any("users.get"))
						equal(t, entry["status"], any(float64(201)))
					} else {
						equal(t, entry["route_name"], any("private.get"))
						equal(t, entry["status"], any(float64(401)))
					}
				}
			})
		}
	})
	t.Run("StaticFileReplacementPolicy", func(t *testing.T) {
		directory := t.TempDir()
		name := filepath.Join(directory, "asset.txt")
		must(t, os.WriteFile(name, []byte("public"), 0600))
		must(t, os.WriteFile(filepath.Join(directory, ".env"), []byte("private"), 0600))
		root, err := os.OpenRoot(directory)
		must(t, err)
		t.Cleanup(func() { root.Close() })
		r := factory(t)
		must(t, r.AddPublicDir("/assets", root))
		h := final(t, r)
		equal(t, request(h, "GET", "/assets/asset.txt", "").Body.String(), "public")
		// Confined roots are live filesystems, not immutable content snapshots.
		must(t, os.WriteFile(name, []byte("changed"), 0600))
		equal(t, request(h, "GET", "/assets/asset.txt", "").Body.String(), "changed")
		must(t, os.Remove(name))
		must(t, os.Symlink(".env", name))
		equal(t, request(h, "GET", "/assets/asset.txt", "").Code, 404)
	})
}

func decodeLogs(t *testing.T, data []byte) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		var entry map[string]any
		if err := json.Unmarshal(line, &entry); err != nil {
			t.Fatal(err)
		}
		out = append(out, entry)
	}
	return out
}
