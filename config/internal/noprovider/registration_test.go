package noprovider_test

import (
	"errors"
	"testing"

	"github.com/gomnium/gomnium/config"
	"github.com/gomnium/gomnium/registry"
)

func TestImportingConfigDoesNotRegisterImplementations(t *testing.T) {
	if len(config.Providers()) != 0 {
		t.Fatal(config.Providers())
	}
	if p, err := config.New("koanf", map[string]any{}); p != nil || !errors.Is(err, registry.ErrNotFound) {
		t.Fatalf("%v %v", p, err)
	}
}
