package scheduler_test

import (
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/gomnium/gomnium/registry"
	"github.com/gomnium/gomnium/scheduler"
	"github.com/gomnium/gomnium/scheduler/gocron"
)

type nilProvider struct{ scheduler.Provider }

var registrationSequence atomic.Uint64

func TestRegistry(t *testing.T) {
	suffix := registrationSequence.Add(1)
	_, err := scheduler.New("missing-provider", gocron.Options{})
	if !errors.Is(err, registry.ErrNotFound) {
		t.Fatal(err)
	}
	_, err = scheduler.New(gocron.Name, nil)
	if !errors.Is(err, registry.ErrInvalidOptions) {
		t.Fatal(err)
	}
	if !slices.Contains(scheduler.Providers(), gocron.Name) {
		t.Fatal(scheduler.Providers())
	}
	names := scheduler.Providers()
	names[0] = "mutated"
	if slices.Contains(scheduler.Providers(), "mutated") {
		t.Fatal("aliased names")
	}
	if err := scheduler.Register("Gocron", gocron.New, nil); !errors.Is(err, registry.ErrDuplicate) {
		t.Fatal(err)
	}
	if err := scheduler.Register[gocron.Options]("nil-factory", nil, nil); !errors.Is(err, registry.ErrInvalidFactory) {
		t.Fatal(err)
	}
	for _, name := range []string{"nil-provider", "typed-nil-provider"} {
		scheduler.MustRegister(fmt.Sprintf("%s-%d", name, suffix), func(struct{}) (scheduler.Provider, error) {
			if name == "nil-provider" {
				return nil, nil
			}
			var p *nilProvider
			return p, nil
		}, nil)
		_, err := scheduler.New(fmt.Sprintf("%s-%d", name, suffix), struct{}{})
		if !errors.Is(err, scheduler.ErrInvalidProvider) {
			t.Fatal(err)
		}
	}
	expected := errors.New("construction failed")
	if err := scheduler.Register(fmt.Sprintf("failing-factory-%d", suffix), func(struct{}) (scheduler.Provider, error) { return nil, expected }, nil); err != nil {
		t.Fatal(err)
	}
	_, err = scheduler.New(fmt.Sprintf("failing-factory-%d", suffix), struct{}{})
	if !errors.Is(err, expected) {
		t.Fatal(err)
	}
	defer func() {
		if recover() == nil {
			t.Error("MustRegister did not panic")
		}
	}()
	scheduler.MustRegister("gocron", gocron.New, nil)
}
