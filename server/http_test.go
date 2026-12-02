package server

import (
	"context"
	"embed"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/gomnium/gomnium/router"
)

//go:embed testdata/public/*
var assets embed.FS

func TestStaticSPAHealthCORSAndPublicConfiguration(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "index.html", "<html>application</html>")
	writeFile(t, dir, "assets/app.js", "console.log('public')")
	writeFile(t, dir, "favicon.ico", "ico")
	writeFile(t, dir, ".env", "DO_NOT_LEAK")
	// Confined roots and Router reject symlinks, including hidden aliases.
	outside := writeFile(t, t.TempDir(), "private", "DO_NOT_LEAK")
	must(t, os.Symlink(outside, filepath.Join(dir, "assets", "escape")))
	writeFile(t, dir, "locales/manifest.json", `{"format":"publication"}`)
	c := testConfig()
	c.HTTP.Static = []StaticConfig{{Path: "/", File: filepath.Join(dir, "index.html")}, {Path: "/assets/", Directory: filepath.Join(dir, "assets"), CacheControl: "public, max-age=31536000, immutable"}, {Path: "/favicon.ico", File: filepath.Join(dir, "favicon.ico")}}
	c.HTTP.SPA.Enabled = true
	c.HTTP.SPA.Directory = dir
	c.HTTP.SPA.ExcludePrefixes = []string{"/rpc"}
	c.Locale.PublicDirectory = filepath.Join(dir, "locales")
	c.HTTP.PublicConfigPath = "/frontend.json"
	c.HTTP.CORS = CORSConfig{Enabled: true, Origins: []string{"https://client.example"}, Methods: []string{"GET"}, Headers: []string{"Content-Type"}}
	// SPA rejects root-level private files. Remove the deliberate secret before
	// initialization; the assets mount itself still exercises hidden rejection.
	must(t, os.Remove(filepath.Join(dir, ".env")))
	s := newApp(t, Options{Config: c})
	must(t, s.Init(t.Context()))
	must(t, s.Router().GET("/api/ping", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "pong") })))
	must(t, s.Router().GET("/matched", http.NotFoundHandler()))
	must(t, s.Router().AddSecureRoute("GET", "/private", http.NotFoundHandler(), router.RouteOptions{}))
	must(t, s.Router().SetGuard(router.GuardFunc(func(*http.Request, router.Route) (router.Identity, error) {
		return router.Identity{}, router.ErrUnauthenticated
	})))
	must(t, s.SetPublicConfig(map[string]any{"appName": "Example", "features": map[string]bool{"registration": true}}))
	must(t, s.Start(t.Context()))
	for _, tc := range []struct {
		method, path string
		status       int
		body         string
	}{
		{"GET", "/", 200, "application"}, {"HEAD", "/", 200, ""}, {"POST", "/", 405, ""}, {"GET", "/assets/app.js", 200, "console.log"}, {"GET", "/favicon.ico", 200, "ico"}, {"GET", "/assets/missing.js", 404, ""}, {"GET", "/assets/escape", 404, ""}, {"GET", "/assets/.env", 404, ""},
		{"GET", "/employees/42", 200, "application"}, {"GET", "/api/unknown", 404, ""}, {"GET", "/rpc/unknown", 404, ""}, {"GET", "/missing.js", 404, ""}, {"POST", "/employees/42", 404, ""},
		{"POST", "/api/ping", 405, ""}, {"GET", "/api/ping", 200, "pong"}, {"GET", "/matched", 404, ""}, {"GET", "/private", 401, ""},
		{"GET", "/locales/manifest.json", 200, "publication"}, {"GET", "/locales/missing", 404, ""}, {"GET", "/frontend.json", 200, "gomnium.public.v1"}, {"HEAD", "/employees/42", 200, ""},
	} {
		code, body, headers := request(t, s, tc.method, tc.path)
		if code != tc.status || !strings.Contains(body, tc.body) || strings.Contains(body, "DO_NOT_LEAK") {
			t.Fatal(tc, code, body)
		}
		if tc.path == "/" && (headers.Get("Location") != "" || tc.method == "HEAD" && body != "") {
			t.Fatal(tc, headers, body)
		}
		if tc.path == "/assets/app.js" && !strings.Contains(headers.Get("Cache-Control"), "immutable") {
			t.Fatal(headers)
		}
		if tc.path == "/employees/42" && tc.method == "GET" && headers.Get("Cache-Control") != "no-cache" {
			t.Fatal(headers)
		}
	}
	for _, p := range []string{"/api/ping", "/unknown"} {
		req, err := http.NewRequest("OPTIONS", "http://"+s.Address()+p, nil)
		must(t, err)
		req.Header.Set("Origin", "https://client.example")
		req.Header.Set("Access-Control-Request-Method", "GET")
		resp, err := http.DefaultClient.Do(req)
		must(t, err)
		resp.Body.Close()
		grant := resp.Header.Get("Access-Control-Allow-Origin")
		if (p == "/api/ping") != (grant == "https://client.example") {
			t.Fatal(p, resp.StatusCode, grant)
		}
	}
	// Router owns traversal, Accept/fetch, 405 and failure preservation.
	h := s.http.Handler
	for _, p := range []string{"/assets/%2e%2e/private", "/assets/%252e%252e/private"} {
		r := httptest.NewRequest("GET", p, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if strings.Contains(w.Body.String(), "DO_NOT_LEAK") {
			t.Fatal(p)
		}
	}
}

func TestEmbeddedAndPrefixedSPA(t *testing.T) {
	c := testConfig()
	c.HTTP.SPA.Enabled = true
	c.HTTP.SPA.Prefix = "/app"
	c.HTTP.SPA.Index = "testdata/public/index.html"
	s := newApp(t, Options{Config: c, SPAFS: assets})
	must(t, s.Init(t.Context()))
	must(t, s.Router().AddPublicFS("/app/assets", assets, "testdata/public"))
	must(t, s.Start(t.Context()))
	for _, tc := range []struct {
		path   string
		status int
	}{{"/app/deep/route", 200}, {"/outside", 404}, {"/app/api/missing", 404}, {"/app/assets/missing", 404}, {"/app/assets/hello.txt", 200}} {
		code, _, _ := request(t, s, "GET", tc.path)
		if code != tc.status {
			t.Fatal(tc, code)
		}
	}
}

func TestStaticFailureAndDisabledHealth(t *testing.T) {
	for _, tc := range []struct {
		source  string
		file    bool
		private bool
	}{{"missing", false, false}, {".", false, false}, {"/", false, false}, {"missing", true, false}, {"public", false, true}} {
		t.Run(tc.source+string(rune('0'+boolInt(tc.file))), func(t *testing.T) {
			c := testConfig()
			dir := tc.source
			if tc.private {
				dir = t.TempDir()
				writeFile(t, dir, "config.yaml", "secret")
			}
			mount := StaticConfig{Path: "/assets", Directory: dir}
			if tc.file {
				mount.Directory = ""
				mount.File = filepath.Join(t.TempDir(), "missing.ico")
			}
			c.HTTP.Static = []StaticConfig{mount}
			s := newApp(t, Options{Config: c})
			if err := s.Init(t.Context()); err == nil || strings.Contains(err.Error(), "secret") {
				t.Fatal(err)
			}
		})
	}
	c := testConfig()
	c.HTTP.Health.Enabled = false
	s := newApp(t, Options{Config: c})
	must(t, s.Init(t.Context()))
	must(t, s.Start(t.Context()))
	if code, _, _ := request(t, s, "GET", "/health/live"); code != 404 {
		t.Fatal(code)
	}
	w := httptest.NewRecorder()
	s.setState(Failed)
	s.live(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 503 {
		t.Fatal(w.Code)
	}
	if s.Ready(nil) {
		t.Fatal("nil ready")
	}
	for _, f := range []fstest.MapFS{{}, {"index.html": {Data: nil}}} {
		c := testConfig()
		c.HTTP.SPA.Enabled = true
		s := newApp(t, Options{Config: c, SPAFS: f})
		if err := s.Init(t.Context()); err == nil {
			t.Fatal("invalid SPA accepted")
		}
	}
}
func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func TestRegistrationFailures(t *testing.T) {
	for _, target := range []string{"health-live", "health-ready", "public", "static", "spa", "cors", "auth"} {
		t.Run(target, func(t *testing.T) {
			c := testConfig()
			var files fs.FS
			p := "/health/live"
			switch target {
			case "health-ready":
				p = "/health/ready"
			case "public":
				c.HTTP.PublicConfigPath = "/public"
				p = "/public"
			case "static":
				dir := t.TempDir()
				writeFile(t, dir, "a", "a")
				c.HTTP.Static = []StaticConfig{{Path: "/assets", Directory: dir}}
				p = "/assets/"
			case "spa":
				c.HTTP.SPA.Enabled = true
				files = fstest.MapFS{"index.html": {Data: []byte("shell")}}
			case "cors":
				c.HTTP.CORS.Enabled = true
			}
			s := newApp(t, Options{Config: c, SPAFS: files})
			if target == "spa" || target == "cors" || target == "auth" {
				_, err := s.Router().Finalize()
				must(t, err)
			} else {
				must(t, s.Router().GET(p, http.NotFoundHandler()))
			}
			err := s.Init(context.Background())
			if err == nil {
				t.Fatal("registration conflict accepted")
			}
		})
	}
	if closeListener(&errorListener{}) == nil {
		t.Fatal("close failure lost")
	}
}

type errorListener struct{}

func (*errorListener) Accept() (net.Conn, error) { return nil, errors.New("private") }
func (*errorListener) Close() error              { return errors.New("private") }
func (*errorListener) Addr() net.Addr            { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1} }
