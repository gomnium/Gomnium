package provider_test

import (
	"errors"
	"testing"

	"github.com/gomnium/gomnium/registry"
	"github.com/gomnium/gomnium/registry/internal/testing/module"
	_ "github.com/gomnium/gomnium/registry/internal/testing/provider"
)

func TestBlankImportMixedCase(t *testing.T) {
	for _, name := range []string{"greeting", "GREETING", "GrEeTiNg"} {
		p, err := module.New(name, map[string]any{"message": " Hello, MiXeD Case "})
		if err != nil || p.Message() != " Hello, MiXeD Case " {
			t.Fatalf("blank import %q: %v, %v", name, p, err)
		}
	}
	p, err := module.New("NuMbEr", 42)
	if err != nil || p.Message() != "42" {
		t.Fatalf("blank import number: %v, %v", p, err)
	}
}

func TestMixedCaseProviderErrors(t *testing.T) {
	for _, data := range []map[string]any{
		{},
		{"message": 42},
		{"Message": "case-sensitive configuration key"},
		{"message": "hello", "extra": true},
	} {
		p, err := module.New("GrEeTiNg", data)
		if p != nil || !errors.Is(err, registry.ErrInvalidOptions) {
			t.Fatalf("decoder error for %v: %v, %v", data, p, err)
		}
	}
	p, err := module.New("GrEeTiNg", map[string]any{"message": ""})
	if p != nil || err == nil || errors.Is(err, registry.ErrInvalidOptions) {
		t.Fatalf("constructor error: %v, %v", p, err)
	}
}
