package koanf_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/gomnium/gomnium/config"
	"github.com/gomnium/gomnium/config/koanf"
)

func TestFileReadLimit(t *testing.T) {
	const limit = 1 << 20
	const document = `{"state_dir":"/app/state"}`
	path := file(t, "exact.json", document+strings.Repeat(" ", limit-len(document)))
	oversized := file(t, "oversized.json", document+strings.Repeat(" ", limit-len(document)+1))
	type settings struct {
		StateDir string `koanf:"state_dir"`
	}
	for _, tc := range []struct {
		name string
		path string
		want error
	}{
		{name: "exact limit", path: path},
		{name: "one byte over", path: oversized, want: config.ErrRead},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := koanf.New(koanf.Options{Files: []koanf.File{{Path: tc.path, MaxBytes: limit}}})
			if err != nil {
				t.Fatal(err)
			}
			got, err := config.Load[settings](p, nil)
			if !errors.Is(err, tc.want) {
				t.Fatalf("Load error = %v, want %v", err, tc.want)
			}
			if tc.want == nil && got.StateDir != "/app/state" {
				t.Fatalf("state_dir = %q", got.StateDir)
			}
		})
	}
}

func TestRecoveryDecodesStateDirWithInvalidRuntimeSetting(t *testing.T) {
	type recoverySettings struct {
		StateDir string `koanf:"state_dir"`
	}
	type startupSettings struct {
		StateDir string        `koanf:"state_dir"`
		Timeout  time.Duration `koanf:"timeout"`
	}

	path := file(t, "app.json", `{"state_dir":"/app/state","timeout":"bad-duration"}`)
	options := koanf.Options{Files: []koanf.File{{Path: path, MaxBytes: 1 << 20}}}
	startup, err := koanf.New(options)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := config.Load[startupSettings](startup, nil); !errors.Is(err, config.ErrDecode) {
		t.Fatalf("startup error = %v, want %v", err, config.ErrDecode)
	}
	if _, err := config.Load[recoverySettings](startup, nil); !errors.Is(err, config.ErrDecode) {
		t.Fatalf("strict subset error = %v, want %v", err, config.ErrDecode)
	}

	options.AllowUnknownFields = true
	recovery, err := koanf.New(options)
	if err != nil {
		t.Fatal(err)
	}
	got, err := config.Load[recoverySettings](recovery, nil)
	if err != nil || got.StateDir != "/app/state" {
		t.Fatalf("recovery state_dir = %q, error = %v", got.StateDir, err)
	}
	if _, err := config.Load[startupSettings](recovery, nil); !errors.Is(err, config.ErrDecode) {
		t.Fatalf("matched field error = %v, want %v", err, config.ErrDecode)
	}
}

func TestRecoveryIgnoresUnrelatedNullInFile(t *testing.T) {
	path := file(t, "app.json", `{"state_dir":"/app/state","workflow":null}`)
	options := koanf.Options{Files: []koanf.File{{Path: path, MaxBytes: 1 << 20}}}
	type recoverySettings struct {
		StateDir string `koanf:"state_dir"`
	}
	type startupSettings struct {
		StateDir string   `koanf:"state_dir"`
		Workflow []string `koanf:"workflow"`
	}
	startup, err := koanf.New(options)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := config.Load[startupSettings](startup, nil); !errors.Is(err, config.ErrParse) {
		t.Fatalf("startup error = %v, want %v", err, config.ErrParse)
	}
	options.AllowUnknownFields = true
	recovery, err := koanf.New(options)
	if err != nil {
		t.Fatal(err)
	}
	got, err := config.Load[recoverySettings](recovery, nil)
	if err != nil || got.StateDir != "/app/state" {
		t.Fatalf("recovery state_dir = %q, error = %v", got.StateDir, err)
	}
	if _, err := config.Load[startupSettings](recovery, nil); !errors.Is(err, config.ErrParse) {
		t.Fatalf("selected null field error = %v, want %v", err, config.ErrParse)
	}
}

func TestDynamicFileLimitRequiresWholeBytes(t *testing.T) {
	path := file(t, "app.json", `{}`)
	newProvider := func(limit float64) (config.Provider, error) {
		return config.New("koanf", map[string]any{
			"files": []any{map[string]any{"path": path, "max_bytes": limit}},
		})
	}
	for _, invalid := range []float64{0.5, -0.5, 1 << 63} {
		if _, err := newProvider(invalid); !errors.Is(err, config.ErrInvalidOptions) {
			t.Fatalf("max_bytes %v: got %v, want invalid options", invalid, err)
		}
	}
	p, err := newProvider(1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := config.Load[struct{}](p, nil); !errors.Is(err, config.ErrRead) {
		t.Fatalf("max_bytes 1: got %v, want read limit", err)
	}
}
