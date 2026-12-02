//go:build integration

package server

import (
	"errors"
	"testing"

	fixture "github.com/gomnium/gomnium/internal/testing/postgres"
)

// Runs only in trusted dev/CI; no reset, migration or application schema is needed.
func TestRealPostgresConfiguredApplication(t *testing.T) {
	url := fixture.Start(t)
	c := testConfig()
	c.Database = DatabaseConfig{Default: "main", Connections: map[string]ProviderConfig{"main": {Provider: "postgres", Options: map[string]any{"url": url, "max_open_conns": 2, "connect_timeout": "3s"}}}}
	c.Cache = CacheConfig{Default: "main", Providers: map[string]ProviderConfig{"main": {Provider: "memory"}}}
	s := newApp(t, Options{Config: c})
	must(t, s.Init(t.Context()))
	db, err := s.Database("")
	must(t, err)
	var n int
	must(t, db.QueryRowContext(t.Context(), "SELECT 42").Scan(&n))
	if n != 42 {
		t.Fatal(n)
	}
	must(t, s.Start(t.Context()))
	if code, _, _ := request(t, s, "GET", "/health/ready"); code != 200 {
		t.Fatal(code)
	}
	must(t, s.Shutdown(t.Context()))
	if err = db.PingContext(t.Context()); err == nil {
		t.Fatal("owned pool open")
	}
	if _, err = s.Database(""); !errors.Is(err, ErrDependency) {
		t.Fatal(err)
	}
}
