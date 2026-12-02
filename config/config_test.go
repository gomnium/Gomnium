package config_test

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/gomnium/gomnium/config"
	"github.com/gomnium/gomnium/registry"
)

type record struct{ Name string }
type loader func(any) error

func (f loader) Load(dst any) error { return f(dst) }

type nilLoader struct{}

func (*nilLoader) Load(any) error { return nil }

type valueLoader struct{}

func (valueLoader) Load(dst any) error { dst.(*record).Name = "value"; return nil }

var id atomic.Uint64

func TestRegistrationUsesExistingRegistry(t *testing.T) {
	name := fmt.Sprintf("config-test-%d", id.Add(1))
	type options struct{ Name string }
	var calls atomic.Int64
	factory := func(o options) (config.Provider, error) {
		calls.Add(1)
		return loader(func(dst any) error { dst.(*record).Name = o.Name; return nil }), nil
	}
	decodeErr := errors.New("bad options")
	decode := func(data map[string]any) (options, error) {
		s, ok := data["name"].(string)
		if !ok {
			return options{}, decodeErr
		}
		return options{Name: s}, nil
	}
	if err := config.Register(name, factory, decode); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 0 {
		t.Fatal("registration constructed a provider")
	}
	if err := config.Register(strings.ToUpper(name), factory, nil); !errors.Is(err, registry.ErrDuplicate) {
		t.Fatal(err)
	}
	names := config.Providers()
	if !slices.IsSorted(names) || !slices.Contains(names, name) {
		t.Fatal(names)
	}
	names[0] = "mutated"
	if reflect.DeepEqual(names, config.Providers()) {
		t.Fatal("mutable registry inspection")
	}
	for _, o := range []any{options{Name: "typed"}, map[string]any{"name": "dynamic"}} {
		p, err := config.New(strings.ToUpper(name), o)
		if err != nil {
			t.Fatal(err)
		}
		got, err := config.Load[record](p, nil)
		if err != nil || got.Name == "" {
			t.Fatalf("%+v %v", got, err)
		}
	}
	if calls.Load() != 2 {
		t.Fatal("New reused a cached instance")
	}
	for _, tc := range []struct {
		name    string
		options any
		want    error
	}{{"missing-config-provider", options{}, registry.ErrNotFound}, {"", options{}, registry.ErrInvalidName}, {name, nil, registry.ErrInvalidOptions}, {name, 42, registry.ErrInvalidOptions}, {name, map[string]any{}, registry.ErrInvalidOptions}} {
		p, err := config.New(tc.name, tc.options)
		if p != nil || !errors.Is(err, tc.want) {
			t.Fatalf("%v %v", p, err)
		}
	}
	if _, err := config.New(name, map[string]any{}); !errors.Is(err, decodeErr) {
		t.Fatal("decoder error identity lost")
	}
	if err := config.Register[options](name+"-nil", nil, nil); !errors.Is(err, registry.ErrInvalidFactory) {
		t.Fatal(err)
	}
	constructorErr := errors.New("constructor")
	if err := config.Register(name+"-error", func(options) (config.Provider, error) { return nil, constructorErr }, nil); err != nil {
		t.Fatal(err)
	}
	if p, err := config.New(name+"-error", options{}); p != nil || !errors.Is(err, constructorErr) {
		t.Fatalf("%v %v", p, err)
	}
	config.MustRegister(name+"-must", factory, nil)
	defer func() {
		if err, ok := recover().(error); !ok || !errors.Is(err, registry.ErrDuplicate) {
			t.Error("MustRegister did not panic with duplicate error")
		}
	}()
	config.MustRegister(name+"-must", factory, nil)
}

func TestNilProvidersAndTypedLoad(t *testing.T) {
	for _, p := range []config.Provider{nil, (*nilLoader)(nil), loader(nil)} {
		if _, err := config.Load[record](p, nil); !errors.Is(err, config.ErrInvalidProvider) {
			t.Fatal(err)
		}
		name := fmt.Sprintf("nil-provider-%d", id.Add(1))
		config.MustRegister(name, func(struct{}) (config.Provider, error) { return p, nil }, nil)
		if got, err := config.New(name, struct{}{}); got != nil || !errors.Is(err, config.ErrInvalidProvider) {
			t.Fatalf("%v %v", got, err)
		}
	}
	called := false
	p := loader(func(any) error { called = true; return nil })
	if _, err := config.Load[int](p, nil); !errors.Is(err, config.ErrInvalidType) || called {
		t.Fatalf("%v; called=%v", err, called)
	}
	got, err := config.Load[record](valueLoader{}, nil)
	if err != nil || got.Name != "value" {
		t.Fatalf("%+v %v", got, err)
	}
	sentinel := errors.New("provider")
	p = func(dst any) error { dst.(*record).Name = "partial"; return sentinel }
	got, err = config.Load[record](p, nil)
	if got != (record{}) || !errors.Is(err, sentinel) {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestCustomProviderAndIndependentRegistry(t *testing.T) {
	type ownConfig struct {
		Text      string `custom:"message"`
		Transform func(string) string
	}
	// A different implementation can use its own tags and types without importing
	// Koanf or satisfying its strict schema. Core knows only Provider.Load.
	factory := func(message string) (config.Provider, error) {
		return loader(func(dst any) error {
			cfg, ok := dst.(*ownConfig)
			if !ok {
				return config.ErrInvalidType
			}
			*cfg = ownConfig{Text: message, Transform: strings.ToUpper}
			return nil
		}), nil
	}
	r := registry.New[config.Provider]()
	registry.MustRegister(r, "custom", factory, nil)
	p, err := r.Create("CUSTOM", "independent")
	if err != nil {
		t.Fatal(err)
	}
	got, err := config.Load[ownConfig](p, func(v ownConfig) error {
		if v.Text == "" {
			return config.Invalid("Text")
		}
		return nil
	})
	if err != nil || got.Transform(got.Text) != "INDEPENDENT" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestValidationPolicyIsIndependentOfProviderTags(t *testing.T) {
	type child struct{ Port int }
	type settings struct {
		Server  *child `custom:"renamed"`
		Labels  map[string]string
		private int
	}
	p := loader(func(dst any) error { *dst.(*settings) = settings{Server: &child{Port: 42}}; return nil })
	for _, tc := range []struct{ input, want string }{{"Server.Port", "Server.Port"}, {"Server.Unknown", "Server"}, {"Labels.secret", "Labels"}, {"private", ""}, {"Unknown", ""}} {
		got, err := config.Load[settings](p, func(settings) error { return config.Invalid(tc.input) })
		var detail *config.Error
		if !reflect.DeepEqual(got, settings{}) || !errors.Is(err, config.ErrValidation) || !errors.As(err, &detail) || detail.Field != tc.want {
			t.Fatalf("%+v %v", got, err)
		}
	}
	const secret = "fixture-secret-not-real"
	if _, err := config.Load[settings](p, func(settings) error { return errors.New(secret) }); err == nil || strings.Contains(err.Error(), secret) {
		t.Fatal("unsafe validation diagnostics")
	}
}

func TestConcurrentRegistrationAndCreation(t *testing.T) {
	prefix := fmt.Sprintf("concurrent-config-%d", id.Add(1))
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Go(func() {
			name := fmt.Sprintf("%s-%d", prefix, i)
			if err := config.Register(name, func(n int) (config.Provider, error) { return valueLoader{}, nil }, nil); err != nil {
				t.Error(err)
			}
			for j := 0; j < 20; j++ {
				p, err := config.New(name, j)
				if err != nil {
					t.Error(err)
					return
				}
				if _, err := config.Load[record](p, nil); err != nil {
					t.Error(err)
				}
				_ = config.Providers()
			}
		})
	}
	wg.Wait()
}
