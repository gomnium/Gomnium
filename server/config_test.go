package server

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gomnium/gomnium/config/koanf"
	"github.com/gomnium/gomnium/router"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func testConfig() Config {
	c := DefaultConfig()
	c.Server.Port = 0
	c.Server.Banner.Enabled = false
	return c
}
func newApp(t *testing.T, o Options) *Server {
	t.Helper()
	if o.Config.App.Name == "" {
		o.Config = testConfig()
	}
	o.LogOutput = io.Discard
	s, err := New(o)
	must(t, err)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = s.Shutdown(ctx)
	})
	return s
}
func writeFile(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	must(t, os.MkdirAll(filepath.Dir(p), 0700))
	must(t, os.WriteFile(p, []byte(body), 0600))
	return p
}

func TestConfigurationLoadPrecedenceAndSnapshot(t *testing.T) {
	if _, err := NewFromFile("testdata/config.yaml"); err != nil {
		t.Fatal(err)
	}
	bound, err := Load(koanf.Options{Defaults: map[string]any{"database": map[string]any{"default": "main", "connections": map[string]any{"main": map[string]any{"provider": "postgres", "options": map[string]any{"url": "placeholder"}}}}}, Env: map[string]string{"DATABASE_URL": "database.connections.main.options.url"}, LookupEnv: func(string) (string, bool) { return "private-test-url", true }})
	must(t, err)
	if bound.Database.Connections["main"].Options["url"] != "private-test-url" {
		t.Fatal("provider environment binding lost")
	}
	f := writeFile(t, t.TempDir(), "app.yaml", `app:
  name: Example
server:
  port: 8181
  banner:
    enabled: false
cache:
  default: main
  providers:
    main:
      provider: memory
      options:
        gc_interval: -1s
`)
	c, err := Load(koanf.Options{Defaults: map[string]any{"app": map[string]any{"name": "Default"}}, Files: []koanf.File{{Path: f}}, EnvPrefix: "APP_", Env: map[string]string{"SELECTED_PORT": "server.port"}, LookupEnv: func(k string) (string, bool) {
		switch k {
		case "SELECTED_PORT":
			return "8282", true
		case "APP_APP__NAME":
			return "Environment", true
		}
		return "", false
	}, Overrides: map[string]any{"app": map[string]any{"name": "Explicit"}}})
	must(t, err)
	if c.App.Name != "Explicit" || c.Server.Port != 8282 || c.HTTP.ReadHeaderTimeout != 5*time.Second {
		t.Fatal(c.App, c.Server.Port)
	}
	s := newApp(t, Options{Config: c})
	p := c.Cache.Providers["main"]
	p.Options["gc_interval"] = "bad"
	must(t, s.Init(t.Context()))
	must(t, s.Init(t.Context()))
	_, err = s.Cache("")
	must(t, err)
	app, err := NewFromFile(f)
	must(t, err)
	must(t, app.Shutdown(t.Context()))
	for _, o := range []koanf.Options{
		{Files: []koanf.File{{Path: f + "missing"}}},
		{EnvPrefix: "bad="},
		{Overrides: map[string]any{"app": map[string]any{"unknown": "DO_NOT_LEAK"}}},
		{Overrides: map[string]any{"server": map[string]any{"port": "DO_NOT_LEAK"}}},
		{Overrides: map[string]any{"server": map[string]any{"port": -1}}},
	} {
		_, err = Load(o)
		if err == nil || strings.Contains(err.Error(), "DO_NOT_LEAK") {
			t.Fatal(err)
		}
	}
	_, err = NewFromFile(f + "missing")
	if err == nil {
		t.Fatal("missing config accepted")
	}
}

func TestConfigurationValidation(t *testing.T) {
	for i, mutate := range []func(*Config){
		func(c *Config) { c.App.Name = "" }, func(c *Config) { c.App.Environment = "bad\n" }, func(c *Config) { c.App.Version = "\x1b" },
		func(c *Config) { c.App.Name = "   " }, func(c *Config) { c.App.Name = "\xff" },
		func(c *Config) { c.Server.Host = "user:secret@host" }, func(c *Config) { c.Server.Host = "-bad" }, func(c *Config) { c.Server.Host = strings.Repeat("a", 254) }, func(c *Config) { c.Server.Host = "bad..host" },
		func(c *Config) { c.Server.Port = -1 }, func(c *Config) { c.Server.Port = 65536 }, func(c *Config) { c.Server.ShutdownTimeout = 0 }, func(c *Config) { c.Server.InitTimeout = -1 }, func(c *Config) { c.HTTP.ReadHeaderTimeout = 0 }, func(c *Config) { c.HTTP.WriteTimeout = -1 }, func(c *Config) { c.HTTP.MaxHeaderBytes = -1 }, func(c *Config) { c.Server.Banner.Color = "bad" },
		func(c *Config) { c.HTTP.CORS = CORSConfig{Enabled: true, Origins: []string{"*"}, Credentials: true} },
		func(c *Config) { c.HTTP.Static = []StaticConfig{{Path: "/assets"}} }, func(c *Config) { c.HTTP.Static = []StaticConfig{{Path: "/assets", File: "a", Directory: "b"}} },
		func(c *Config) {
			c.HTTP.Static = []StaticConfig{{Path: "/assets", Directory: "a", CacheControl: "bad\n"}}
		},
		func(c *Config) { c.HTTP.Static = []StaticConfig{{Path: "/x/", File: "a"}} }, func(c *Config) {
			c.HTTP.Static = []StaticConfig{{Path: "/x", File: "a"}, {Path: "/x/", Directory: "b"}}
		},
		func(c *Config) { c.HTTP.Static = []StaticConfig{{Path: "/", Directory: "a"}} }, func(c *Config) { c.HTTP.Static = []StaticConfig{{Path: "/a/../b", Directory: "a"}} },
		func(c *Config) { c.HTTP.Health.ReadyPath = c.HTTP.Health.LivePath }, func(c *Config) { c.HTTP.Health.Timeout = 0 }, func(c *Config) { c.HTTP.Health.LivePath = "not-absolute" },
		func(c *Config) { c.HTTP.PublicConfigPath = "/health/live" }, func(c *Config) { c.Locale = LocaleConfig{PublicDirectory: "a", Path: "/"} },
		func(c *Config) { c.HTTP.SPA.Enabled = true; c.HTTP.SPA.Prefix = "//" }, func(c *Config) { c.HTTP.SPA.Enabled = true; c.HTTP.SPA.Index = "../index.html" }, func(c *Config) { c.HTTP.SPA.Enabled = true; c.HTTP.SPA.ExcludePrefixes = []string{"/"} },
	} {
		c := testConfig()
		mutate(&c)
		if err := c.Validate(); err == nil {
			t.Fatalf("case %d accepted", i)
		}
	}
	for _, host := range []string{"", "127.0.0.1", "::1", "localhost", "app.example"} {
		c := testConfig()
		c.Server.Host = host
		must(t, c.Validate())
	}
	for _, p := range []string{".", ".hidden", "a/.secret", "a\\b", "a\x00b"} {
		if safeName(p) {
			t.Fatal(p)
		}
	}
}

func TestOptionsValidationAndMissingAccess(t *testing.T) {
	for i, mutate := range []func(*Options){
		func(o *Options) { o.Config.Logging.Level = "secret" }, func(o *Options) { o.Config.Logging.Format = "bad" },
		func(o *Options) { o.Config.Database.Default = "missing" }, func(o *Options) { o.Config.Cache.Default = "missing" },
		func(o *Options) {
			o.Config.Cache.Providers = map[string]ProviderConfig{"main": {Provider: "DO_NOT_LEAK"}}
		},
		func(o *Options) {
			o.Config.Database.Connections = map[string]ProviderConfig{"main": {Provider: "DO_NOT_LEAK"}}
		},
		func(o *Options) { o.Config.Scheduler.Enabled = true; o.Config.Scheduler.Provider = "missing" },
		func(o *Options) { o.OwnScheduler = true }, func(o *Options) { o.Middleware = []router.Middleware{nil} }, func(o *Options) { o.Checks = []Check{nil} },
		func(o *Options) { o.Scheduler = (*testScheduler)(nil) },
		func(o *Options) { o.Components = []Component{{Name: "empty"}} }, func(o *Options) {
			o.Components = []Component{{Name: "same", Stop: func(context.Context) error { return nil }}, {Name: "same", Stop: func(context.Context) error { return nil }}}
		},
		func(o *Options) { o.Databases = map[string]DatabaseResource{"main": {}} }, func(o *Options) { o.Caches = map[string]CacheResource{"main": {}} },
		func(o *Options) { var w *os.File; o.Output = w }, func(o *Options) { var w *os.File; o.LogOutput = w },
		func(o *Options) { o.Config.HTTP.SPA.Enabled = true },
		func(o *Options) {
			o.Config.Cache.Providers = map[string]ProviderConfig{"main": {Provider: "memory", Options: map[string]any{"object": make(chan int)}}}
		},
	} {
		o := Options{Config: testConfig()}
		mutate(&o)
		_, err := New(o)
		if err == nil || strings.Contains(err.Error(), "DO_NOT_LEAK") {
			t.Fatalf("case %d: %v", i, err)
		}
	}
	s := newApp(t, Options{})
	if s.Logger() != nil || s.Ready(t.Context()) || s.Address() != "" {
		t.Fatal("premature init")
	}
	if _, err := s.Database(""); !errors.Is(err, ErrDependency) {
		t.Fatal(err)
	}
	if _, err := s.Cache(""); !errors.Is(err, ErrDependency) {
		t.Fatal(err)
	}
	if _, err := s.Mailer(); !errors.Is(err, ErrDependency) {
		t.Fatal(err)
	}
	if _, err := s.Scheduler(); !errors.Is(err, ErrDependency) {
		t.Fatal(err)
	}
	if _, err := s.Locale(); !errors.Is(err, ErrDependency) {
		t.Fatal(err)
	}
}
