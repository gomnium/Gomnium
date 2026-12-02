package registration_test

import (
	"context"
	"slices"
	"testing"

	"github.com/gomnium/gomnium/scheduler"
	_ "github.com/gomnium/gomnium/scheduler/gocron"
	_ "github.com/gomnium/gomnium/scheduler/internal/testing/provider"
)

func TestBlankImport(t *testing.T) {
	if !slices.Equal(scheduler.Providers(), []string{"fixture", "gocron"}) {
		t.Fatal(scheduler.Providers())
	}
	for _, name := range scheduler.Providers() {
		var options any = map[string]any{"location": "UTC", "max_concurrent": 2}
		if name == "fixture" {
			options = struct{}{}
		}
		p, err := scheduler.New(name, options)
		if err != nil {
			t.Fatal(err)
		}
		if p.Status() != scheduler.Created {
			t.Fatal(p.Status())
		}
		if err := p.Shutdown(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
}
