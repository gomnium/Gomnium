// Package registration exercises a consumer that only blank-imports Memory.
package registration_test

import (
	"errors"
	"testing"

	"github.com/gomnium/gomnium/cache"
	_ "github.com/gomnium/gomnium/cache/memory"
	_ "github.com/gomnium/gomnium/cache/valkey"
	"github.com/gomnium/gomnium/registry"
)

func TestBlankImport(t *testing.T) {
	m, err := cache.New("memory", map[string]any{"gc_interval": "-1ns"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := m.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := m.Set("key", "value", cache.NoExpiration); err != nil {
		t.Fatal(err)
	}
	item, err := m.Get("key")
	if err != nil || item.Value != "value" {
		t.Fatalf("%+v, %v", item, err)
	}
}

func TestValkeyBlankImport(t *testing.T) {
	found := false
	for _, name := range cache.Providers() {
		if name == "valkey" {
			found = true
		}
	}
	if !found {
		t.Fatal("Valkey was not registered by init")
	}
	// Correct map decoding reaches constructor validation without a server.
	if m, err := cache.New("valkey", map[string]any{}); m != nil || err == nil || errors.Is(err, registry.ErrNotFound) || errors.Is(err, registry.ErrInvalidOptions) {
		t.Fatalf("%v %v", m, err)
	}
}
