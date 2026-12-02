package module_test

import (
	"testing"

	"github.com/gomnium/gomnium/registry/internal/testing/module"
	_ "github.com/gomnium/gomnium/registry/internal/testing/provider"
)

// This consumer has no normal import of the provider package and does not call
// any registration function. Successful construction depends entirely on init.
func TestBlankImport(t *testing.T) {
	p, err := module.New("greeting", map[string]any{"message": "hello"})
	if err != nil || p.Message() != "hello" {
		t.Fatalf("blank import: %v, %v", p, err)
	}
}
