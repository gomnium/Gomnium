package registration_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/gomnium/gomnium/config"
	"github.com/gomnium/gomnium/config/configtest"
	_ "github.com/gomnium/gomnium/config/internal/testing/provider"
	_ "github.com/gomnium/gomnium/config/koanf"
)

func TestBlankImports(t *testing.T) {
	if !slices.Equal(config.Providers(), []string{"fixture-json", "koanf"}) {
		t.Fatal(config.Providers())
	}
	configtest.Run(t, func(t *testing.T) config.Provider {
		p, err := config.New("KOANF", map[string]any{"defaults": configtest.Data()})
		if err != nil {
			t.Fatal(err)
		}
		return p
	})
}

func TestIndependentProviderContract(t *testing.T) {
	configtest.Run(t, func(t *testing.T) config.Provider {
		p, err := config.New("FIXTURE-JSON", map[string]any{"name": "configured"})
		if err != nil {
			t.Fatal(err)
		}
		return p
	})
	p, err := config.New("fixture-json", map[string]any{"name": false})
	if p != nil || !errors.Is(err, config.ErrInvalidOptions) {
		t.Fatalf("%v %v", p, err)
	}
}
