package cors

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gomnium/gomnium/router"
	"github.com/gomnium/gomnium/router/stdlib"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func request(h http.Handler, method, origin, desired, headers string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://backend.example/api", nil)
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	if desired != "" {
		r.Header.Set("Access-Control-Request-Method", desired)
	}
	if headers != "" {
		r.Header.Set("Access-Control-Request-Headers", headers)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
func grantless(t *testing.T, h http.Header) {
	t.Helper()
	for key := range h {
		if strings.HasPrefix(strings.ToLower(key), "access-control-") {
			t.Fatal(h)
		}
	}
}
func appRouter(t *testing.T, o Options, app http.Handler) *router.Router {
	t.Helper()
	r, err := router.New(stdlib.Name, stdlib.Options{})
	must(t, err)
	mw, err := New(o)
	must(t, err)
	must(t, r.Use(mw))
	must(t, r.GET("/api", app))
	return r
}
func finalized(t *testing.T, r *router.Router) http.Handler {
	t.Helper()
	h, err := r.Finalize()
	must(t, err)
	return h
}

func TestOptionValidation(t *testing.T) {
	for _, o := range []Options{
		{AllowedOrigins: []string{"*"}, AllowCredentials: true}, {AllowedOrigins: []string{"*", "https://app.example"}},
		{AllowedOrigins: []string{"https://*.example"}}, {AllowedOrigins: []string{"null"}}, {AllowedOrigins: []string{"https://app.example/"}},
		{AllowedOrigins: []string{"https://user:password@app.example"}}, {AllowedOrigins: []string{"ftp://app.example"}},
		{AllowedOrigins: []string{"https://app.example?"}}, {AllowedOrigins: []string{"https://app.example#fragment"}},
		{AllowedOrigins: []string{"https://app.example:0"}}, {AllowedOrigins: []string{"https://app.example:65536"}}, {AllowedOrigins: []string{"https://app.example:"}},
		{AllowedOrigins: []string{"https://-bad.example"}}, {AllowedOrigins: []string{"https://bad-.example"}}, {AllowedOrigins: []string{"https://bad..example"}},
		{AllowedOrigins: []string{"https://[invalid]"}}, {AllowedOrigins: []string{"http://[fe80::1%25eth0]"}},
		{AllowedOrigins: []string{"https://" + strings.Repeat("a", 64) + ".example"}}, {AllowedOrigins: []string{"https://" + strings.Repeat("a.", 130) + "com"}},
		{AllowedMethods: []string{"get"}}, {AllowedMethods: []string{"TRACE"}}, {AllowedMethods: []string{"CONNECT"}}, {AllowedMethods: []string{"*"}}, {AllowedMethods: []string{"GET POST"}},
		{AllowedHeaders: []string{"*"}}, {AllowedHeaders: []string{"Bad Header"}}, {AllowedHeaders: []string{"X-CR\r\nInjected"}}, {AllowedHeaders: []string{""}},
		{ExposedHeaders: []string{"*"}}, {ExposedHeaders: []string{"Set-Cookie"}}, {ExposedHeaders: []string{"Set-Cookie2"}},
		{MaxAge: -time.Second}, {MaxAge: time.Millisecond}, {MaxAge: 25 * time.Hour},
	} {
		middleware, err := New(o)
		if middleware != nil || !errors.Is(err, ErrInvalidOptions) {
			t.Fatalf("%v %v", middleware, err)
		}
	}
	for _, origin := range []string{"https://APP.example:8443", "http://localhost:5173", "http://127.0.0.1:5173", "http://[::1]:5173", "https://app.example.", "*"} {
		_, err := New(Options{AllowedOrigins: []string{origin}, MaxAge: 24 * time.Hour})
		must(t, err)
	}
}

func TestDefaultsOriginsAndOptionCopies(t *testing.T) {
	var called int
	app := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called++
		w.Header()["access-control-allow-origin"] = []string{"unsafe"}
		w.Header().Set("Access-Control-Allow-Headers", "*")
		w.WriteHeader(200)
	})
	h := finalized(t, appRouter(t, Options{}, app))
	w := request(h, "GET", "https://app.example", "", "")
	if w.Code != 403 || called != 0 {
		t.Fatal(w.Code, called)
	}
	grantless(t, w.Header())
	w = request(h, "GET", "", "", "")
	if w.Code != 200 || called != 1 {
		t.Fatal(w.Code, called)
	}
	grantless(t, w.Header())
	origins := []string{"https://APP.example:8443"}
	methods := []string{"GET"}
	headers := []string{"Authorization"}
	exposed := []string{"X-One", "x-one"}
	middleware, err := New(Options{AllowedOrigins: origins, AllowedMethods: methods, AllowedHeaders: headers, ExposedHeaders: exposed})
	must(t, err)
	origins[0] = "https://evil.example"
	methods[0] = "DELETE"
	headers[0] = "X-Unsafe"
	exposed[0] = "X-Unsafe"
	r, err := router.New("stdlib", stdlib.Options{})
	must(t, err)
	must(t, r.Use(middleware))
	must(t, r.GET("/api", app))
	h = finalized(t, r)
	w = request(h, "OPTIONS", "https://app.example:8443", "GET", "authorization")
	if w.Code != 204 || w.Header().Get("Access-Control-Allow-Origin") != "https://app.example:8443" {
		t.Fatal(w.Code, w.Header())
	}
	w = request(h, "GET", "https://app.example:8443", "", "")
	if w.Header().Get("Access-Control-Expose-Headers") != "X-One" {
		t.Fatal(w.Header())
	}
	w = request(h, "GET", "https://app.example:8444", "", "")
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
	grantless(t, w.Header())
	w = request(h, "HEAD", "https://app.example:8443", "", "")
	if w.Code != 403 {
		t.Fatal("methods must be explicit", w.Code)
	}
}

func TestMalformedRequestsAndStandaloneFailClosed(t *testing.T) {
	o := Options{AllowedOrigins: []string{"https://app.example"}, AllowedHeaders: []string{"Authorization"}}
	h := finalized(t, appRouter(t, o, http.NotFoundHandler()))
	for _, headers := range []http.Header{
		{"Origin": {"https://app.example", "https://evil.example"}, "Access-Control-Request-Method": {"GET"}},
		{"Origin": {"https://app.example https://evil.example"}, "Access-Control-Request-Method": {"GET"}},
		{"Origin": {"https://app.example"}, "Access-Control-Request-Method": {"GET", "POST"}},
		{"Origin": {"https://app.example"}, "Access-Control-Request-Method": {"GET"}, "Access-Control-Request-Headers": {"*"}},
		{"Origin": {"https://app.example"}, "Access-Control-Request-Method": {"*"}},
	} {
		q := httptest.NewRequest("OPTIONS", "/api", nil)
		q.Header = headers
		w := httptest.NewRecorder()
		h.ServeHTTP(w, q)
		if w.Code != 400 {
			t.Fatal(w.Code)
		}
		grantless(t, w.Header())
	}
	middleware, err := New(o)
	must(t, err)
	called := false
	standalone := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true }))
	w := request(standalone, "OPTIONS", "https://app.example", "GET", "")
	if w.Code != 403 || called {
		t.Fatal(w.Code, called)
	}
	grantless(t, w.Header())
	w = request(standalone, "GET", "https://app.example", "", "")
	if !called || w.Header().Get("Access-Control-Allow-Origin") == "" {
		t.Fatal(w.Header())
	}
}

func TestWildcardAndDeniedSubgroup(t *testing.T) {
	r, err := router.New("stdlib", stdlib.Options{})
	must(t, err)
	outer, err := New(Options{AllowedOrigins: []string{"*"}, ExposedHeaders: []string{"X-One", "X-Two"}, MaxAge: time.Hour})
	must(t, err)
	must(t, r.Use(outer))
	must(t, r.GET("/api", http.NotFoundHandler()))
	group, err := r.Group("/exact")
	must(t, err)
	inner, err := New(Options{AllowedOrigins: []string{"https://app.example"}, ExposedHeaders: []string{"X-Two"}})
	must(t, err)
	must(t, group.Use(inner))
	must(t, group.GET("", http.NotFoundHandler()))
	excluded, err := r.Group("/excluded")
	must(t, err)
	deny, err := New(Options{})
	must(t, err)
	must(t, excluded.Use(deny))
	must(t, excluded.GET("", http.NotFoundHandler()))
	h := finalized(t, r)
	w := request(h, "OPTIONS", "https://app.example", "GET", "")
	if w.Code != 204 || w.Header().Get("Access-Control-Allow-Origin") != "*" || w.Header().Get("Access-Control-Allow-Headers") != "" {
		t.Fatal(w.Code, w.Header())
	}
	for _, tc := range []struct {
		path   string
		status int
		origin string
	}{{"/exact", 204, "https://app.example"}, {"/excluded", 403, ""}} {
		q := httptest.NewRequest("OPTIONS", tc.path, nil)
		q.Header.Set("Origin", "https://app.example")
		q.Header.Set("Access-Control-Request-Method", "GET")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, q)
		if w.Code != tc.status || w.Header().Get("Access-Control-Allow-Origin") != tc.origin {
			t.Fatal(w.Code, w.Header())
		}
		if tc.status == 403 {
			grantless(t, w.Header())
		} else if w.Header().Get("Access-Control-Max-Age") != "" {
			t.Fatal("zero child max age must tighten parent", w.Header())
		}
	}
	q := httptest.NewRequest("GET", "/exact", nil)
	q.Header.Set("Origin", "https://app.example")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, q)
	if w.Header().Get("Access-Control-Allow-Origin") != "https://app.example" || w.Header().Get("Access-Control-Expose-Headers") != "X-Two" {
		t.Fatal(w.Header())
	}
}

func TestPreflightShortCircuitCannotGrant(t *testing.T) {
	r, err := router.New("stdlib", stdlib.Options{})
	must(t, err)
	mw, err := New(Options{AllowedOrigins: []string{"https://app.example"}})
	must(t, err)
	must(t, r.Use(mw))
	must(t, r.Use(func(http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "0")
			w.WriteHeader(204)
		})
	}))
	must(t, r.GET("/api", http.NotFoundHandler()))
	h := finalized(t, r)
	w := request(h, "OPTIONS", "https://app.example", "GET", "")
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
	grantless(t, w.Header())
	// Route middleware is after authentication and must not opt in to preflight.
	another, err := router.New("stdlib", stdlib.Options{})
	must(t, err)
	must(t, another.GET("/api", http.NotFoundHandler(), router.RouteOptions{Middleware: []router.Middleware{mw}}))
	if _, err := another.Finalize(); !errors.Is(err, router.ErrInvalidRoute) {
		t.Fatal(err)
	}
}

type streamingWriter struct {
	*httptest.ResponseRecorder
	statuses           []int
	hijacked, deadline bool
}

func (w *streamingWriter) WriteHeader(code int) {
	w.statuses = append(w.statuses, code)
	if code >= 200 || code == 101 {
		w.ResponseRecorder.WriteHeader(code)
	}
}
func (w *streamingWriter) ReadFrom(reader io.Reader) (int64, error) {
	return io.Copy(w.ResponseRecorder, reader)
}
func (w *streamingWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.hijacked = true
	return nil, nil, errors.New("test hijack")
}
func (w *streamingWriter) SetWriteDeadline(time.Time) error { w.deadline = true; return nil }

type justReader struct{ io.Reader }

func TestStreamingCapabilitiesAndHeaderCommit(t *testing.T) {
	mw, err := New(Options{AllowedOrigins: []string{"https://app.example"}})
	must(t, err)
	app := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := w.(http.Flusher); !ok {
			t.Error("lost Flusher")
		}
		if _, ok := w.(http.Hijacker); !ok {
			t.Error("lost Hijacker")
		}
		if _, ok := w.(http.Pusher); ok {
			t.Error("invented Pusher")
		}
		w.Header().Set("Vary", "*")
		w.WriteHeader(103)
		w.WriteHeader(201)
		w.WriteHeader(202)
		must(t, http.NewResponseController(w).SetWriteDeadline(time.Now()))
		must(t, http.NewResponseController(w).Flush())
		_, err := io.WriteString(w, "one")
		must(t, err)
		_, err = io.Copy(w, justReader{strings.NewReader("two")})
		must(t, err)
		if _, _, err = w.(http.Hijacker).Hijack(); err == nil {
			t.Error("hijack error lost")
		}
	})
	writer := &streamingWriter{ResponseRecorder: httptest.NewRecorder()}
	q := httptest.NewRequest("GET", "/", nil)
	q.Header.Set("Origin", "https://app.example")
	mw(app).ServeHTTP(writer, q)
	if writer.Code != 201 || writer.Body.String() != "onetwo" || !writer.Flushed || !writer.hijacked || !writer.deadline {
		t.Fatal(writer)
	}
	if !reflect.DeepEqual(writer.statuses, []int{103, 201, 202}) {
		t.Fatal(writer.statuses)
	}
	if writer.Header().Get("Vary") != "*" || writer.Header().Get("Access-Control-Allow-Origin") != "https://app.example" {
		t.Fatal(writer.Header())
	}
	// Exercise first-write/ReadFrom/Flush commits before any explicit header.
	for _, write := range []func(http.ResponseWriter){func(w http.ResponseWriter) { fmt.Fprint(w, "body") }, func(w http.ResponseWriter) { io.Copy(w, justReader{strings.NewReader("body")}) }, func(w http.ResponseWriter) { http.NewResponseController(w).Flush() }} {
		writer = &streamingWriter{ResponseRecorder: httptest.NewRecorder()}
		mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { write(w) })).ServeHTTP(writer, q)
		if writer.Header().Get("Access-Control-Allow-Origin") == "" {
			t.Fatal(writer.Header())
		}
	}
}

func TestScopeExclusionAndOriginRewrite(t *testing.T) {
	r, err := router.New("stdlib", stdlib.Options{})
	must(t, err)
	mw, err := New(Options{AllowedOrigins: []string{"https://app.example", "https://other.example"}})
	must(t, err)
	group, err := r.Group("/enabled")
	must(t, err)
	must(t, group.Use(mw))
	must(t, group.GET("", http.NotFoundHandler()))
	called := false
	must(t, r.GET("/api", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true })))
	h := finalized(t, r)
	w := request(h, "OPTIONS", "https://app.example", "GET", "")
	if w.Code != 403 || called {
		t.Fatal(w.Code, called)
	}
	grantless(t, w.Header())
	another, err := router.New("stdlib", stdlib.Options{})
	must(t, err)
	must(t, another.Use(mw))
	must(t, another.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r = r.Clone(r.Context())
			r.Header.Set("Origin", "https://other.example")
			next.ServeHTTP(w, r)
		})
	}))
	must(t, another.Use(mw))
	must(t, another.GET("/api", http.NotFoundHandler()))
	w = request(finalized(t, another), "GET", "https://app.example", "", "")
	if w.Code != 400 {
		t.Fatal(w.Code)
	}
	grantless(t, w.Header())
}

func TestImplicitPreflightShortCircuitIsDenied(t *testing.T) {
	r, err := router.New("stdlib", stdlib.Options{})
	must(t, err)
	mw, err := New(Options{AllowedOrigins: []string{"https://app.example"}})
	must(t, err)
	must(t, r.Use(mw))
	must(t, r.Use(func(http.Handler) http.Handler { return http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}) }))
	must(t, r.GET("/api", http.NotFoundHandler()))
	w := request(finalized(t, r), "OPTIONS", "https://app.example", "GET", "")
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
	grantless(t, w.Header())
}

func TestRewrittenPreflightFieldsCannotWidenPolicy(t *testing.T) {
	for _, field := range []string{"Access-Control-Request-Method", "Access-Control-Request-Headers"} {
		t.Run(field, func(t *testing.T) {
			r, err := router.New("stdlib", stdlib.Options{})
			must(t, err)
			if field == "Access-Control-Request-Headers" {
				parent, err := New(Options{AllowedOrigins: []string{"https://app.example"}, AllowedHeaders: []string{"Authorization"}})
				must(t, err)
				must(t, r.Use(parent))
			}
			must(t, r.Use(func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
					clone := q.Clone(q.Context())
					value := "POST"
					if field == "Access-Control-Request-Headers" {
						value = "X-Other"
					}
					clone.Header.Set(field, value)
					next.ServeHTTP(w, clone)
				})
			}))
			group, err := r.Group("/api")
			must(t, err)
			allowedHeaders := []string{"X-Other"}
			if field == "Access-Control-Request-Method" {
				allowedHeaders = append(allowedHeaders, "Authorization")
			}
			child, err := New(Options{AllowedOrigins: []string{"https://app.example"}, AllowedMethods: []string{"GET", "POST"}, AllowedHeaders: allowedHeaders})
			must(t, err)
			must(t, group.Use(child))
			must(t, group.GET("", http.NotFoundHandler()))
			w := request(finalized(t, r), "OPTIONS", "https://app.example", "GET", "Authorization")
			if w.Code != 400 {
				t.Fatal(w.Code, w.Header())
			}
			grantless(t, w.Header())
		})
	}
}
