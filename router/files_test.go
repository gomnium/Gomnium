package router_test

import (
	"bufio"
	"embed"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gomnium/gomnium/router"
	"github.com/gomnium/gomnium/router/stdlib"
)

//go:embed testdata/assets
var embeddedAssets embed.FS

func TestEmbeddedMountWithNativeMatching(t *testing.T) {
	r, err := router.New("stdlib", stdlib.Options{})
	if err != nil {
		t.Fatal(err)
	}
	g, err := r.Group("/api")
	if err != nil {
		t.Fatal(err)
	}
	if err = g.AddPublicFS("/assets", embeddedAssets, "testdata/assets"); err != nil {
		t.Fatal(err)
	}
	h, err := r.Finalize()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path   string
		status int
		body   string
	}{{"/api/assets/hello.txt", 200, "embedded hello\n"}, {"/api/assets/", 404, "404 page not found\n"}, {"/assets/hello.txt", 404, "404 page not found\n"}, {"/api/assets/.env", 404, "404 page not found\n"}} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
		if w.Code != tc.status || w.Body.String() != tc.body {
			t.Errorf("%s: %d %q", tc.path, w.Code, w.Body.String())
		}
	}
	q := httptest.NewRequest("GET", "/api/assets/hello.txt", nil)
	q.Header.Set("Range", "bytes=0-7")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, q)
	if w.Code != 206 || w.Body.String() != "embedded" {
		t.Fatalf("range: %d %q", w.Code, w.Body.String())
	}
}

func TestNativeServerHEADSecurityAndOptions(t *testing.T) {
	r, err := router.New("stdlib", stdlib.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var called atomic.Int32
	if err = r.SetGuard(router.GuardFunc(func(*http.Request, router.Route) (router.Identity, error) {
		return router.Identity{}, router.ErrUnauthenticated
	})); err != nil {
		t.Fatal(err)
	}
	if err = r.AddSecureRoute("GET", "/private/{id}", http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { called.Add(1); fmt.Fprint(w, "secret") }), router.RouteOptions{}); err != nil {
		t.Fatal(err)
	}
	h, err := r.Finalize()
	if err != nil {
		t.Fatal(err)
	}
	// A local test listener exercises the real HTTP server's HEAD body suppression.
	server := httptest.NewServer(h)
	defer server.Close()
	for _, method := range []string{"GET", "HEAD", "OPTIONS"} {
		q, err := http.NewRequest(method, server.URL+"/private/42", nil)
		if err != nil {
			t.Fatal(err)
		}
		response, err := server.Client().Do(q)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(response.Body)
		response.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		status := 401
		if method == "OPTIONS" {
			status = 405
			if response.Header.Get("Allow") != "GET, HEAD" {
				t.Error(response.Header)
			}
		}
		if response.StatusCode != status {
			t.Fatal(response.StatusCode)
		}
		if method == "HEAD" && len(body) != 0 {
			t.Fatal("HEAD body")
		}
		if strings.Contains(string(body), "secret") {
			t.Fatal("protected content leaked")
		}
	}
	if called.Load() != 0 {
		t.Fatal("handler executed on denial")
	}
	// Native request parsing rejects malformed escapes before Router matching.
	if _, err := http.ReadRequest(bufio.NewReader(strings.NewReader("GET /private/%zz HTTP/1.1\r\nHost: localhost\r\n\r\n"))); err == nil {
		t.Fatal("malformed URL accepted")
	}
}
