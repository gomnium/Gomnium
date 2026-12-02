package koanf_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/gomnium/gomnium/config"
	"github.com/gomnium/gomnium/config/configtest"
	"github.com/gomnium/gomnium/config/koanf"
	"github.com/gomnium/gomnium/registry"
)

func TestProviderContract(t *testing.T) {
	configtest.Run(t, func(t *testing.T) config.Provider {
		p, err := koanf.New(koanf.Options{Defaults: configtest.Data()})
		if err != nil {
			t.Fatal(err)
		}
		return p
	})
}

func TestConstructorSnapshotsAndDoesNoSourceIO(t *testing.T) {
	calls := 0
	path := filepath.Join(t.TempDir(), "later.json")
	defaults := map[string]any{"name": "original"}
	env := map[string]string{"APP_NAME": "name"}
	files := []koanf.File{{Path: path}}
	overrides := map[string]any{"server": map[string]any{"port": 42}}
	p, err := koanf.New(koanf.Options{Defaults: defaults, Files: files, Env: env, LookupEnv: func(string) (string, bool) { calls++; return "", false }, Overrides: overrides})
	if err != nil || calls != 0 {
		t.Fatalf("constructor performed source I/O: %v, calls=%d", err, calls)
	}
	defaults["name"] = "changed"
	env["APP_NAME"] = "unknown"
	files[0].Path = "wrong"
	overrides["server"].(map[string]any)["port"] = 999
	if err := os.WriteFile(path, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := config.Load[settings](p, nil)
	if err != nil || got.Name != "original" || got.Server.Port != 42 || calls != 1 {
		t.Fatalf("%+v %v; calls=%d", got, err, calls)
	}
	if err := os.WriteFile(path, []byte(`{"name":"reloaded"}`), 0600); err != nil {
		t.Fatal(err)
	}
	got, err = config.Load[settings](p, nil)
	if err != nil || got.Name != "reloaded" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestDynamicProviderOptions(t *testing.T) {
	p, err := config.New("KOANF", map[string]any{
		"defaults":  map[string]any{"name": "base"},
		"files":     []any{map[string]any{"path": file(t, "app.json", `{"name":"file"}`), "optional": false}},
		"env":       map[string]any{"APP_NAME": "name"},
		"overrides": map[string]any{"name": "override"},
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := config.Load[settings](p, nil)
	if err != nil || got.Name != "override" {
		t.Fatalf("%+v %v", got, err)
	}
	for _, data := range []map[string]any{{"unknown": "fixture-secret"}, {"defaults": 42}, {"files": []any{map[string]any{"path": 42}}}, {"files": []any{map[string]any{"path": "test.json", "optional": "true"}}}, {"env": map[string]any{"NAME": 42}}, {"env_prefix": 42}, {"lookup_env": func(string) (string, bool) { return "", false }}} {
		if p, err := config.New("koanf", data); p != nil || !errors.Is(err, registry.ErrInvalidOptions) || !errors.Is(err, config.ErrInvalidOptions) {
			t.Fatalf("%v %v", p, err)
		}
	}
	p, err = config.New("koanf", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := config.Load[settings](p, nil); err != nil {
		t.Fatal(err)
	}
}

func TestDynamicConstructorValidationAndNilOptions(t *testing.T) {
	for _, data := range []map[string]any{
		{"files": []any{map[string]any{"path": "app.ini"}}},
		{"defaults": map[string]any{"name": nil}},
		{"env": map[string]string{"A": "name", "B": "name"}},
	} {
		if p, err := config.New("koanf", data); p != nil || !errors.Is(err, config.ErrInvalidOptions) {
			t.Fatalf("%v %v", p, err)
		}
	}
	if p, err := config.New("koanf", map[string]any{"files": []any{map[string]any{"path": "app.json", "misspelled": true}}}); p != nil || !errors.Is(err, registry.ErrInvalidOptions) {
		t.Fatalf("%v %v", p, err)
	}
	if p, err := config.New("koanf", nil); p != nil || !errors.Is(err, registry.ErrInvalidOptions) {
		t.Fatalf("%v %v", p, err)
	}
	var empty map[string]any
	if p, err := config.New("koanf", empty); p == nil || err != nil {
		t.Fatalf("%v %v", p, err)
	}
}
