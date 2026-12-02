package router

import (
	"bufio"
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gomnium/gomnium/registry"
)

type compiler func([]Definition, http.Handler) (http.Handler, error)

func (f compiler) Compile(d []Definition, n http.Handler) (http.Handler, error) { return f(d, n) }
func noopProvider() Provider {
	return compiler(func(d []Definition, n http.Handler) (http.Handler, error) {
		if len(d) > 0 {
			return d[0].Handler, nil
		}
		return n, nil
	})
}
func testRouter(t *testing.T) *Router {
	t.Helper()
	r := &Router{provider: noopProvider(), names: map[string]int{}, patterns: map[string]int{}, notFound: http.NotFoundHandler(), errorHandler: defaultError}
	r.root = &Group{router: r, access: Public}
	return r
}
func noerr(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func wantErr(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("%v != %v", err, want)
	}
}
func app() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "ok") })
}

var registrationSequence atomic.Uint64

func TestRegistry(t *testing.T) {
	name := fmt.Sprintf("test-registry-%d", registrationSequence.Add(1))
	factory := func(o int) (Provider, error) {
		if o < 0 {
			return nil, registry.ErrInvalidOptions
		}
		return noopProvider(), nil
	}
	noerr(t, Register(name, factory, func(m map[string]any) (int, error) {
		v, ok := m["value"].(int)
		if !ok {
			return 0, errors.New("invalid value")
		}
		return v, nil
	}))
	wantErr(t, Register(strings.ToUpper(name), factory, nil), registry.ErrDuplicate)
	wantErr(t, Register("bad name", factory, nil), registry.ErrInvalidName)
	wantErr(t, Register[int](name+".nil-factory", nil, nil), registry.ErrInvalidFactory)
	for _, tc := range []struct {
		name    string
		options any
		err     error
	}{{"unknown", 0, registry.ErrNotFound}, {name, nil, registry.ErrInvalidOptions}, {name, "wrong", registry.ErrInvalidOptions}, {name, -1, registry.ErrInvalidOptions}, {name, map[string]any{}, registry.ErrInvalidOptions}} {
		_, err := New(tc.name, tc.options)
		wantErr(t, err, tc.err)
	}
	a, err := New(strings.ToUpper(name), 0)
	noerr(t, err)
	b, err := New(name, map[string]any{"value": 1})
	noerr(t, err)
	if a == b || a.root == b.root {
		t.Fatal("shared instance")
	}
	names := Providers()
	if len(names) == 0 {
		t.Fatal("missing registration")
	}
	names[0] = "changed"
	if reflect.DeepEqual(names, Providers()) {
		t.Fatal("mutable names")
	}
	for i, value := range []Provider{nil, compiler(nil)} {
		n := fmt.Sprintf("%s.nil-provider-%d", name, i)
		MustRegister(n, func(int) (Provider, error) { return value, nil }, nil)
		_, err = New(n, 0)
		wantErr(t, err, ErrInvalidProvider)
	}
	defer func() {
		if recover() == nil {
			t.Error("MustRegister did not panic")
		}
	}()
	MustRegister(name, factory, nil)
}

func TestConfigurationValidation(t *testing.T) {
	r := testRouter(t)
	wantErr(t, r.SetGuard(nil), ErrSecurity)
	wantErr(t, r.SetGuard(GuardFunc(nil)), ErrSecurity)
	wantErr(t, r.SetNotFound(http.HandlerFunc(nil)), ErrInvalidRoute)
	wantErr(t, r.SetErrorHandler(nil), ErrInvalidRoute)
	if isNil(42) {
		t.Fatal("non-nil value")
	}
	if _, err := r.Group("/x", GroupOptions{}, GroupOptions{}); err == nil {
		t.Fatal("extra options")
	}
	if _, err := r.SecureGroup("/x", GroupOptions{}, GroupOptions{}); err == nil {
		t.Fatal("extra secure options")
	}
	if _, err := r.SecureGroup("/x", GroupOptions{Access: Public}); err == nil {
		t.Fatal("downgrade")
	}
	for _, name := range []string{".start", "end.", "two..parts", "bad/name", "space name"} {
		if _, err := r.Group("/x", GroupOptions{NamePrefix: name}); err == nil {
			t.Fatal(name)
		}
		wantErr(t, r.GET("/x", app(), RouteOptions{Name: name}), ErrInvalidRoute)
	}
	if _, err := r.Group("/x", GroupOptions{Access: 99}); err == nil {
		t.Fatal("invalid access")
	}
	wantErr(t, r.GET("/x", app(), RouteOptions{Access: 99}), ErrSecurity)
	wantErr(t, r.Handle("GET", "/x", app(), RouteOptions{}, RouteOptions{}), ErrInvalidRoute)
	group, err := r.Group("/scope", GroupOptions{NamePrefix: "scope"})
	noerr(t, err)
	child, err := group.Group("", GroupOptions{})
	noerr(t, err)
	noerr(t, child.POST("", app()))
	noerr(t, child.PUT("/put", app()))
	noerr(t, child.PATCH("/patch", app()))
	noerr(t, child.DELETE("/delete", app()))
	noerr(t, child.HEAD("/head", app()))
	noerr(t, child.OPTIONS("/options", app()))
	noerr(t, r.POST("/post", app()))
	noerr(t, r.PUT("/put", app()))
	noerr(t, r.PATCH("/patch", app()))
	noerr(t, r.DELETE("/delete", app()))
	// Route options and middleware inputs are copied before publication.
	calls := 0
	mw := []Middleware{func(h http.Handler) http.Handler { calls++; return h }}
	noerr(t, r.GET("/copy", app(), RouteOptions{Middleware: mw}))
	mw[0] = nil
	h, err := r.Finalize()
	noerr(t, err)
	if h == nil || calls != 1 {
		t.Fatal("middleware not copied")
	}
}

func TestCompilationFailuresAndPanicBoundary(t *testing.T) {
	for _, stage := range []string{"provider", "route middleware", "group middleware", "global middleware", "nil provider result", "typed nil provider result"} {
		t.Run(stage, func(t *testing.T) {
			r := testRouter(t)
			g, err := r.Group("/group")
			noerr(t, err)
			bad := func(http.Handler) http.Handler { return nil }
			o := RouteOptions{}
			switch stage {
			case "provider":
				r.provider = compiler(func([]Definition, http.Handler) (http.Handler, error) { return nil, ErrConflict })
			case "nil provider result":
				r.provider = compiler(func([]Definition, http.Handler) (http.Handler, error) { return nil, nil })
			case "typed nil provider result":
				r.provider = compiler(func([]Definition, http.Handler) (http.Handler, error) { return http.HandlerFunc(nil), nil })
			case "route middleware":
				o.Middleware = []Middleware{bad}
			case "group middleware":
				noerr(t, g.Use(bad))
			case "global middleware":
				noerr(t, r.Use(bad))
			}
			noerr(t, g.GET("/x", app(), o))
			h, err := r.Finalize()
			if h != nil || err == nil {
				t.Fatalf("%v %v", h, err)
			}
			noerr(t, r.SetNotFound(app())) // failure must unfreeze
		})
	}
	r := testRouter(t)
	first := true
	noerr(t, r.Use(func(next http.Handler) http.Handler {
		if first {
			first = false
			panic("application constructor")
		}
		return next
	}))
	func() {
		defer func() {
			if recover() != "application constructor" {
				t.Error("panic changed")
			}
		}()
		r.Finalize()
	}()
	_, err := r.Finalize()
	noerr(t, err)
}

func TestConcurrentCompilationAttempt(t *testing.T) {
	r := testRouter(t)
	entered := make(chan struct{})
	release := make(chan struct{})
	r.provider = compiler(func([]Definition, http.Handler) (http.Handler, error) { close(entered); <-release; return app(), nil })
	var wg sync.WaitGroup
	wg.Go(func() {
		_, err := r.Finalize()
		if err != nil {
			t.Error(err)
		}
	})
	<-entered
	wantErr(t, r.GET("/late", app()), ErrFinalized)
	// Waiter joins the same in-flight attempt; provider must be invoked once.
	wg.Go(func() {
		_, err := r.Finalize()
		if err != nil {
			t.Error(err)
		}
	})
	close(release)
	wg.Wait()
}

//go:embed testdata/assets
var assets embed.FS

func TestEmbeddedAndFileValidation(t *testing.T) {
	r := testRouter(t)
	noerr(t, r.AddPublicFS("/assets", assets, "testdata/assets"))
	g, err := r.Group("/g")
	noerr(t, err)
	noerr(t, g.AddPublicFS("/assets", assets, ""))
	wantErr(t, r.AddPublicFS("/bad", assets, "../escape"), ErrInvalidRoute)
	wantErr(t, r.AddPublicFS("/bad", assets, "missing"), ErrInvalidRoute)
	var empty embed.FS
	wantErr(t, r.AddPublicFS("/bad", empty, "missing"), ErrInvalidRoute)
	wantErr(t, r.AddPublicDir("/dir", nil), ErrInvalidRoute)
	wantErr(t, r.AddPublicFile("/file", nil, "x"), ErrInvalidRoute)
	directory := t.TempDir()
	root, err := os.OpenRoot(directory)
	noerr(t, err)
	defer root.Close()
	wantErr(t, r.AddPublicFile("/file", root, "."), ErrInvalidRoute)
	wantErr(t, r.AddPublicFile("/{name}", root, "x"), ErrInvalidRoute)
	noerr(t, os.WriteFile(filepath.Join(directory, "file.txt"), []byte("disk"), 0600))
	noerr(t, os.WriteFile(filepath.Join(directory, "unreadable.txt"), []byte("private"), 0000))
	wantErr(t, r.AddPublicFile("/no", root, "unreadable.txt"), ErrInvalidRoute)
	noerr(t, g.AddPublicFile("/file", root, "file.txt"))
	noerr(t, g.SetFavicon(root, "file.txt"))
	noerr(t, g.AddPublicDir("/disk", root))
	secure, err := r.SecureGroup("/secure")
	noerr(t, err)
	wantErr(t, secure.AddPublicDir("/assets", root), ErrSecurity)
	file := fileHandler(root.FS(), func(q *http.Request) string { return strings.TrimPrefix(q.URL.Path, "/") })
	for _, p := range []string{"/file.txt", "/absent", "/unreadable.txt", "/", "/.env", "/a\\b", "/a%2fb"} {
		w := httptest.NewRecorder()
		file.ServeHTTP(w, httptest.NewRequest("GET", p, nil))
		want := 404
		if p == "/file.txt" {
			want = 200
		}
		if w.Code != want {
			t.Fatalf("%s: %d", p, w.Code)
		}
	}
	h, err := r.Finalize()
	noerr(t, err)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/assets/hello.txt", nil))
	if w.Body.String() != "embedded hello\n" {
		t.Fatal(w.Body.String())
	}
	noerr(t, root.Close())
	wantErr(t, checkFile(root.FS(), "file.txt"), ErrInvalidRoute)
}

func TestRecoveryAndRequestLog(t *testing.T) {
	var out bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&out, nil))
	for _, panicValue := range []any{"secret token", http.ErrAbortHandler} {
		h := Recovery(log)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(panicValue) }))
		func() {
			defer func() {
				if recover() != http.ErrAbortHandler {
					t.Error("unsafe recovery")
				}
			}()
			h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/x", nil))
		}()
	}
	if strings.Contains(out.String(), "secret") || strings.Count(out.String(), "HTTP handler panic") != 1 {
		t.Fatal(out.String())
	}
	Recovery(nil)(app()).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
	func() {
		defer func() {
			if recover() != http.ErrAbortHandler {
				t.Error("nil recovery")
			}
		}()
		Recovery(nil)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(1) })).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
	}()
	out.Reset()
	h := withRoute(RequestLog(log)(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		w.WriteHeader(201)
		w.WriteHeader(202)
		fmt.Fprint(w, "hello")
	})), Route{Pattern: "/users/{id}", Name: "users.get"})
	q := httptest.NewRequest("GET", "/users/private?token=secret", nil)
	q.Header.Set("Authorization", "secret")
	h.ServeHTTP(httptest.NewRecorder(), q)
	for _, field := range []string{`"status":201`, `"response_bytes":5`, `"route_name":"users.get"`, `"route_pattern":"/users/{id}"`, `"duration":`} {
		if !strings.Contains(out.String(), field) {
			t.Fatal(out.String())
		}
	}
	if strings.Contains(out.String(), "secret") || strings.Contains(out.String(), "private") {
		t.Fatal("logging leaked request data")
	}
	RequestLog(nil)(app()).ServeHTTP(httptest.NewRecorder(), q)
	if _, ok := IdentityFrom(q); ok {
		t.Fatal("unexpected principal")
	}
	if _, ok := RouteInfo(q); ok {
		t.Fatal("unexpected metadata")
	}
}

type capableWriter struct {
	*httptest.ResponseRecorder
	hijacked bool
	deadline bool
}

func (w *capableWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.hijacked = true
	return nil, nil, errors.New("test hijack")
}
func (w *capableWriter) SetWriteDeadline(time.Time) error { w.deadline = true; return nil }
func TestLogPreservesWriterCapabilities(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	writer := &capableWriter{ResponseRecorder: httptest.NewRecorder()}
	h := RequestLog(log)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := w.(http.Flusher); !ok {
			t.Error("lost Flusher")
		}
		if _, ok := w.(http.Hijacker); !ok {
			t.Error("lost Hijacker")
		}
		if _, ok := w.(http.Pusher); ok {
			t.Error("invented Pusher")
		}
		noerr(t, http.NewResponseController(w).Flush())
		noerr(t, http.NewResponseController(w).SetWriteDeadline(time.Now()))
		_, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			t.Error("hijack error hidden")
		}
	}))
	h.ServeHTTP(writer, httptest.NewRequest("GET", "/", nil))
	if !writer.Flushed || !writer.hijacked || !writer.deadline {
		t.Fatal("capabilities not forwarded")
	}
}

func TestEquivalentHEADSecurityAndRoot(t *testing.T) {
	for _, pair := range [][2]string{{"/users/{id}", "/users/{name}"}, {"/files/{path...}", "/files/{rest...}"}, {"/literal/a", "/literal/%61"}, {"/slash/{$}", "/slash/{$}"}, {"/files/", "/files/{path...}"}, {"/{rest...}", "/"}} {
		r := testRouter(t)
		noerr(t, r.AddSecureRoute("GET", pair[0], app(), RouteOptions{}))
		wantErr(t, r.HEAD(pair[1], app()), ErrSecurity)
	}
	r := testRouter(t)
	noerr(t, r.GET("", app()))
	noerr(t, r.OPTIONS("/", app()))
	_, err := r.Finalize()
	noerr(t, err)
}

func TestGETHEADInvalidPatterns(t *testing.T) {
	for _, headFirst := range []bool{false, true} {
		r := testRouter(t)
		if headFirst {
			noerr(t, r.HEAD("/public", app()))
			wantErr(t, r.AddSecureRoute("GET", "/invalid/{", app(), RouteOptions{}), ErrInvalidRoute)
		} else {
			noerr(t, r.AddSecureRoute("GET", "/invalid/{", app(), RouteOptions{}))
			wantErr(t, r.HEAD("/public", app()), ErrInvalidRoute)
		}
		if len(r.Routes()) != 1 {
			t.Fatal("invalid policy check changed registrations")
		}
	}
}

func TestNestedLogCollectorsRetainFirstMatch(t *testing.T) {
	var output bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&output, nil))
	outer := Route{Name: "outer", Pattern: "/outer/", Tags: []string{"stable"}}
	inner := Route{Name: "inner", Pattern: "/inner"}
	h := RequestLog(log.With("scope", "global-one"))(
		RequestLog(log.With("scope", "global-two"))(
			withRoute(RequestLog(log.With("scope", "group"))(withRoute(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
				info, ok := RouteInfo(q)
				if !ok || info.Name != "inner" {
					t.Error(info)
				}
				info.Tags = append(info.Tags, "mutated")
				w.WriteHeader(204)
			}), inner)), outer)))
	q := httptest.NewRequest("GET", "/outer/", nil)
	h.ServeHTTP(httptest.NewRecorder(), q)
	if strings.Count(output.String(), `"route_name":"outer"`) != 3 {
		t.Fatal(output.String())
	}
	if strings.Contains(output.String(), `"route_name":"inner"`) {
		t.Fatal("inner dispatch replaced outer logging metadata")
	}
	if _, ok := RouteInfo(q); ok {
		t.Fatal("caller request was mutated")
	}
	if len(outer.Tags) != 1 || outer.Tags[0] != "stable" {
		t.Fatal("snapshot mutated")
	}
}
