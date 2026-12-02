package routertest

import (
	"bytes"
	"errors"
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
	"testing/fstest"

	"github.com/gomnium/gomnium/router"
)

const spaIndex = "<!doctype html><html><body>frontend shell</body></html>"

func runSPAContract(t *testing.T, factory Factory) {
	t.Run("SPAOptInAndNotFoundComposition", func(t *testing.T) {
		for _, prefix := range []string{"", "/app"} {
			for _, customFirst := range []bool{false, true} {
				t.Run(fmt.Sprintf("prefix=%q/customFirst=%t", prefix, customFirst), func(t *testing.T) {
					r := factory(t)
					missing := http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { w.WriteHeader(404); fmt.Fprint(w, "custom missing") })
					if customFirst {
						must(t, r.SetNotFound(missing))
					}
					source := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte(spaIndex)}}
					excluded := []string{prefix + "/rpc"}
					must(t, r.SetSPAFallback(router.SPAOptions{FS: source, Prefix: prefix, ExcludePrefixes: excluded}))
					excluded[0] = "/mutated"
					source["index.html"].Data = []byte("mutated after configuration")
					if !customFirst {
						must(t, r.SetNotFound(missing))
					}
					equal(t, len(r.Routes()), 0)
					must(t, r.Use(func(next http.Handler) http.Handler {
						return http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { w.Header().Set("X-Global", "yes"); next.ServeHTTP(w, q) })
					}))
					h := final(t, r)
					for _, p := range []string{"", "/", "/dashboard", "/users/42", "/apiary", "/assets-old/profile", "/dashboard/?tab=details"} {
						target := prefix + p
						if target == "" {
							target = "/"
						}
						for _, method := range []string{"GET", "HEAD"} {
							q := httptest.NewRequest(method, target, nil)
							q.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
							before := q.URL.String()
							w := httptest.NewRecorder()
							h.ServeHTTP(w, q)
							equal(t, w.Code, 200)
							equal(t, w.Header().Get("Content-Type"), "text/html; charset=utf-8")
							equal(t, w.Header().Get("Content-Length"), fmt.Sprint(len(spaIndex)))
							equal(t, w.Header().Get("X-Content-Type-Options"), "nosniff")
							equal(t, w.Header().Get("X-Global"), "yes")
							equal(t, w.Header().Get("Location"), "")
							equal(t, q.URL.String(), before)
							if method == "HEAD" {
								equal(t, w.Body.Len(), 0)
							} else {
								equal(t, w.Body.String(), spaIndex)
							}
						}
					}
					for _, p := range []string{"/api", "/api/users", "/assets", "/assets/missing", "/rpc", "/rpc/users", "/app.js", "/style.css", "/image.png", "/icon.svg", "/font.woff2", "/site.webmanifest", "/source.map", "/file.wasm", "/.env", "/.git/config", "/users/alice.json/details", "/%2e%2e/secrets", "/users%2Fadmin", "/users%5Cadmin", "/%252eenv"} {
						w := spaRequest(h, "GET", prefix+p, "text/html")
						equal(t, w.Code, 404)
						equal(t, w.Body.String(), "custom missing")
					}
					if prefix != "" {
						equal(t, spaRequest(h, "GET", "/application/dashboard", "text/html").Code, 404)
						equal(t, spaRequest(h, "GET", "/dashboard", "text/html").Code, 404)
					}
					for _, method := range []string{"POST", "PUT", "PATCH", "DELETE", "OPTIONS", "TRACE", "CONNECT"} {
						equal(t, spaRequest(h, method, prefix+"/dashboard", "text/html").Code, 404)
					}
					for _, accept := range []string{"", "*/*", "text/*", "application/json", "text/html;q=0", "text/html;q=NaN", "text/html;q=2", "text/html;q=oops", "text/html;q=-1", "text/html;q=0, text/html;q=1", "not a media type", "application/json,text/html;q=0.5", "application/problem+json,text/html;q=0.5", "text/event-stream,text/html;q=0.5"} {
						equal(t, spaRequest(h, "GET", prefix+"/dashboard", accept).Code, 404)
					}
					for _, headers := range []map[string]string{{"Sec-Fetch-Mode": "cors"}, {"Sec-Fetch-Mode": "same-origin"}, {"Sec-Fetch-Dest": "script"}, {"Sec-Fetch-Dest": "image"}, {"Sec-Fetch-Dest": "empty"}, {"X-Requested-With": "XMLHttpRequest"}} {
						q := httptest.NewRequest("GET", prefix+"/dashboard", nil)
						q.Header.Set("Accept", "text/html")
						for k, v := range headers {
							q.Header.Set(k, v)
						}
						w := httptest.NewRecorder()
						h.ServeHTTP(w, q)
						equal(t, w.Code, 404)
					}
					q := httptest.NewRequest("GET", prefix+"/dashboard", nil)
					q.Header.Add("Accept", "application/json;q=0")
					q.Header.Add("Accept", "text/html;q=0.8")
					q.Header.Set("Sec-Fetch-Mode", "navigate")
					q.Header.Set("Sec-Fetch-Dest", "document")
					w := httptest.NewRecorder()
					h.ServeHTTP(w, q)
					equal(t, w.Code, 200)
					q.Header.Set("Sec-Fetch-Dest", "iframe")
					w = httptest.NewRecorder()
					h.ServeHTTP(w, q)
					equal(t, w.Code, 200)
					is(t, r.SetSPAFallback(router.SPAOptions{FS: source}), router.ErrFinalized)
				})
			}
		}
		plain := factory(t)
		h := final(t, plain)
		equal(t, spaRequest(h, "GET", "/dashboard", "text/html").Code, 404)
	})
	t.Run("SPARespectsMatchingSecurityAndStaticMisses", func(t *testing.T) {
		r := factory(t)
		var protected atomic.Int32
		must(t, r.SetSPAFallback(router.SPAOptions{FS: fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte(spaIndex)}}}))
		must(t, r.SetGuard(router.GuardFunc(func(q *http.Request, _ router.Route) (router.Identity, error) {
			switch q.Header.Get("Authorization") {
			case "valid":
				return router.Identity{Subject: "test"}, nil
			case "forbidden":
				return router.Identity{}, router.ErrForbidden
			case "failure":
				return router.Identity{}, errors.New("private credentials")
			default:
				return router.Identity{}, router.ErrUnauthenticated
			}
		})))
		handler := http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { protected.Add(1); fmt.Fprint(w, q.PathValue("id")) })
		must(t, r.AddSecureRoute("GET", "/private/{id}", handler, router.RouteOptions{Name: "private.get"}))
		is(t, r.HEAD("/private/admin", text("unsafe Public HEAD")), router.ErrSecurity)
		must(t, r.AddSecureRoute("GET", "/downloads/{rest...}", text("download"), router.RouteOptions{}))
		must(t, r.AddSecureRoute("GET", "/secure/", text("protected subtree"), router.RouteOptions{}))
		must(t, r.POST("/submit", text("posted")))
		must(t, r.GET("/application-missing", http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { w.WriteHeader(404); fmt.Fprint(w, "application missing") })))
		must(t, r.GET("/files/{path...}", http.NotFoundHandler()))
		directory := t.TempDir()
		must(t, os.WriteFile(filepath.Join(directory, "present.js"), []byte("asset bytes"), 0600))
		root, err := os.OpenRoot(directory)
		must(t, err)
		t.Cleanup(func() { root.Close() })
		must(t, r.AddPublicDir("/static", root))
		h := final(t, r)
		for _, method := range []string{"GET", "HEAD"} {
			for _, tc := range []struct {
				credential string
				status     int
			}{{"", 401}, {"forbidden", 403}, {"failure", 500}} {
				q := httptest.NewRequest(method, "/private/42", nil)
				q.Header.Set("Accept", "text/html")
				q.Header.Set("Authorization", tc.credential)
				w := httptest.NewRecorder()
				h.ServeHTTP(w, q)
				equal(t, w.Code, tc.status)
				if strings.Contains(w.Body.String(), "private credentials") || strings.Contains(w.Body.String(), spaIndex) {
					t.Fatal("guard bypass/error disclosure")
				}
			}
		}
		equal(t, protected.Load(), int32(0))
		for _, method := range []string{"GET", "HEAD", "OPTIONS"} {
			if method == "OPTIONS" {
				w := spaRequest(h, method, "/private/42", "text/html")
				equal(t, w.Code, 405)
				equal(t, w.Header().Get("Allow"), "GET, HEAD")
			} else {
				equal(t, spaRequest(h, method, "/downloads/a/b", "text/html").Code, 401)
			}
		}
		q := httptest.NewRequest("GET", "/private/42", nil)
		q.Header.Set("Accept", "text/html")
		q.Header.Set("Authorization", "valid")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, q)
		equal(t, w.Code, 200)
		equal(t, w.Body.String(), "42")
		equal(t, protected.Load(), int32(1))
		w = spaRequest(h, "GET", "/submit", "text/html")
		equal(t, w.Code, 405)
		equal(t, w.Header().Get("Allow"), "POST")
		equal(t, spaRequest(h, "POST", "/submit", "text/html").Body.String(), "posted")
		equal(t, spaRequest(h, "GET", "/application-missing", "text/html").Body.String(), "application missing")
		equal(t, spaRequest(h, "GET", "/files/missing", "text/html").Code, 404)
		equal(t, spaRequest(h, "GET", "/static/missing", "text/html").Code, 404)
		equal(t, spaRequest(h, "HEAD", "/static/missing", "text/html").Code, 404)
		equal(t, spaRequest(h, "GET", "/static/", "text/html").Code, 404)
		equal(t, spaRequest(h, "GET", "/static/present.js", "text/html").Body.String(), "asset bytes")
		w = spaRequest(h, "GET", "/secure", "text/html")
		equal(t, w.Code, 307)
		equal(t, w.Header().Get("Location"), "/secure/")
		equal(t, spaRequest(h, "GET", "/secure/", "text/html").Code, 401)
		w = spaRequest(h, "GET", "/dashboard//overview", "text/html")
		equal(t, w.Code, 307)
		equal(t, w.Header().Get("Location"), "/dashboard/overview")
		equal(t, spaRequest(h, "GET", "/api/unknown", "text/html").Code, 404)
		// Matched and unmatched requests run concurrently through the same frozen table.
		var wg sync.WaitGroup
		for i := 0; i < 16; i++ {
			wg.Go(func() {
				for j := 0; j < 20; j++ {
					if spaRequest(h, "GET", "/dashboard", "text/html").Code != 200 {
						t.Error("navigation failed")
					}
					if spaRequest(h, "HEAD", "/dashboard", "text/html").Body.Len() != 0 {
						t.Error("HEAD body")
					}
					if spaRequest(h, "GET", "/private/42", "text/html").Code != 401 {
						t.Error("security bypass")
					}
					if spaRequest(h, "GET", "/dashboard.js", "text/html").Code != 404 {
						t.Error("asset fallback")
					}
				}
			})
		}
		wg.Wait()
	})
	t.Run("SPAGlobalLogging", func(t *testing.T) {
		var output bytes.Buffer
		log := slog.New(slog.NewJSONHandler(&output, nil))
		r := factory(t)
		must(t, r.Use(router.RequestLog(log)))
		must(t, r.SetSPAFallback(router.SPAOptions{FS: fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte(spaIndex)}}}))
		h := final(t, r)
		equal(t, spaRequest(h, "GET", "/private-navigation?token=secret", "text/html").Code, 200)
		logs := decodeLogs(t, output.Bytes())
		equal(t, len(logs), 1)
		equal(t, logs[0]["status"], any(float64(200)))
		equal(t, logs[0]["route_pattern"], any(""))
		equal(t, logs[0]["route_name"], any(""))
		if strings.Contains(output.String(), "private-navigation") || strings.Contains(output.String(), "secret") {
			t.Fatal("navigation URL leaked")
		}
	})
}

func spaRequest(h http.Handler, method, target, accept string) *httptest.ResponseRecorder {
	q := httptest.NewRequest(method, target, nil)
	q.Header.Set("Accept", accept)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, q)
	return w
}
