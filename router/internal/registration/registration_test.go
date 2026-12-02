package registration_test

import (
	"errors"
	"github.com/gomnium/gomnium/registry"
	"github.com/gomnium/gomnium/router"
	_ "github.com/gomnium/gomnium/router/internal/testing/provider"
	"testing"
)

func TestBlankImportRegistration(t *testing.T) {
	if _, err := router.New("EXTERNAL-FIXTURE", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := router.New("stdlib", struct{}{}); !errors.Is(err, registry.ErrInvalidOptions) {
		t.Fatal(err)
	}
	a, err := router.New("stdlib", map[string]any{})
	if a != nil || !errors.Is(err, registry.ErrInvalidOptions) {
		t.Fatal(err)
	}
}
