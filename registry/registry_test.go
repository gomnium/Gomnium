package registry_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gomnium/gomnium/registry"
	testmodule "github.com/gomnium/gomnium/registry/internal/testing/module"
	_ "github.com/gomnium/gomnium/registry/internal/testing/provider"
)

type provider interface{ Value() string }

type instance struct{ value string }

func (p *instance) Value() string { return p.value }

type textOptions struct{ Text string }
type numberOptions struct{ Number int }

func newText(o textOptions) (provider, error) { return &instance{value: o.Text}, nil }

func TestCaseInsensitiveNames(t *testing.T) {
	for _, must := range []bool{false, true} {
		t.Run(fmt.Sprintf("MustRegister=%t", must), func(t *testing.T) {
			r := registry.New[provider]()
			decode := func(data map[string]any) (textOptions, error) {
				return textOptions{Text: data["Text"].(string)}, nil
			}
			if must {
				registry.MustRegister(r, "Memory", newText, decode)
			} else if err := registry.Register(r, "Memory", newText, decode); err != nil {
				t.Fatal(err)
			}
			const value = " MiXeD Configuration / mémory "
			data := map[string]any{"Text": value}
			for _, name := range []string{"memory", "MEMORY", "MeMoRy"} {
				if !r.Has(name) {
					t.Fatalf("Has(%q) = false", name)
				}
				for _, options := range []any{textOptions{Text: value}, data} {
					p, err := r.Create(name, options)
					if err != nil || p.Value() != value {
						t.Fatalf("Create(%q, %T): %v, %v", name, options, p, err)
					}
				}
				if err := registry.Register(r, name, newText, nil); !errors.Is(err, registry.ErrDuplicate) {
					t.Fatalf("Register(%q): %v; want ErrDuplicate", name, err)
				}
			}
			if !slices.Equal(r.Names(), []string{"memory"}) || len(data) != 1 || data["Text"] != value {
				t.Fatalf("names=%v, options=%v", r.Names(), data)
			}
		})
	}
}

func TestTypedOptionsAndIndependentInstances(t *testing.T) {
	r := registry.New[provider]()
	var calls int
	registry.MustRegister(r, "text", func(o textOptions) (provider, error) {
		calls++
		return newText(o)
	}, nil)
	if calls != 0 {
		t.Fatal("registration invoked the constructor")
	}
	if err := registry.Register(r, "number", func(o numberOptions) (provider, error) {
		return &instance{value: fmt.Sprint(o.Number)}, nil
	}, nil); err != nil {
		t.Fatal(err)
	}
	first, err := r.Create("text", textOptions{Text: "first"})
	if err != nil || first.Value() != "first" {
		t.Fatalf("first creation: %v, %v", first, err)
	}
	second, err := r.Create("text", textOptions{Text: "second"})
	if err != nil || second.Value() != "second" || first == second || calls != 2 {
		t.Fatalf("independent creation: %v, %v, calls=%d", second, err, calls)
	}
	number, err := r.Create("number", numberOptions{Number: 42})
	if err != nil || number.Value() != "42" {
		t.Fatalf("different options: %v, %v", number, err)
	}
}

func TestDynamicOptions(t *testing.T) {
	r := registry.New[provider]()
	malformed := errors.New("text must be a string")
	var constructorCalls, decoderCalls int
	registry.MustRegister(r, "text", func(o textOptions) (provider, error) {
		constructorCalls++
		return newText(o)
	}, func(data map[string]any) (textOptions, error) {
		decoderCalls++
		text, ok := data["text"].(string)
		if !ok {
			return textOptions{}, malformed
		}
		return textOptions{Text: text}, nil
	})
	tests := []struct {
		name    string
		options any
		want    string
		wantErr error
	}{
		{"typed", textOptions{Text: "typed"}, "typed", nil},
		{"dynamic", map[string]any{"text": "dynamic"}, "dynamic", nil},
		{"wrong field type", map[string]any{"text": 1}, "", malformed},
		{"missing field", map[string]any{}, "", malformed},
		{"nil map", map[string]any(nil), "", malformed},
		{"wrong options", numberOptions{}, "", registry.ErrInvalidOptions},
		{"nil", nil, "", registry.ErrInvalidOptions},
		{"pointer", &textOptions{}, "", registry.ErrInvalidOptions},
		{"different map", map[string]string{"text": "wrong"}, "", registry.ErrInvalidOptions},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := r.Create("TeXt", tt.options)
			if tt.wantErr != nil {
				if p != nil || !errors.Is(err, tt.wantErr) || !errors.Is(err, registry.ErrInvalidOptions) {
					t.Fatalf("got %v, %v; want %v and ErrInvalidOptions", p, err, tt.wantErr)
				}
				if !strings.Contains(err.Error(), `"TeXt"`) {
					t.Fatalf("missing provider name: %v", err)
				}
				return
			}
			if err != nil || p.Value() != tt.want {
				t.Fatalf("got %v, %v; want %q", p, err, tt.want)
			}
		})
	}
	if constructorCalls != 2 || decoderCalls != 4 {
		t.Fatalf("constructor calls=%d, decoder calls=%d", constructorCalls, decoderCalls)
	}
}

func TestOptionsWithoutDecoder(t *testing.T) {
	r := registry.New[provider]()
	registry.MustRegister(r, "text", newText, nil)
	for _, options := range []any{nil, 3, "secret-password", numberOptions{}, &textOptions{}, map[string]any{"text": "no"}} {
		p, err := r.Create("TEXT", options)
		if p != nil || !errors.Is(err, registry.ErrInvalidOptions) {
			t.Fatalf("type %T: got %v, %v", options, p, err)
		}
		if strings.Contains(err.Error(), "secret-password") {
			t.Fatalf("option value exposed in error: %v", err)
		}
	}
	p, err := r.Create("text", textOptions{})
	if err != nil || p.Value() != "" {
		t.Fatalf("zero options: %v, %v", p, err)
	}
}

func TestTypedOptionsTakePrecedence(t *testing.T) {
	t.Run("map", func(t *testing.T) {
		r := registry.New[provider]()
		registry.MustRegister(r, "map", func(o map[string]any) (provider, error) {
			return &instance{value: fmt.Sprint(o["text"])}, nil
		}, func(map[string]any) (map[string]any, error) {
			t.Fatal("decoder called for already typed options")
			return nil, nil
		})
		p, err := r.Create("map", map[string]any{"text": "direct"})
		if err != nil || p.Value() != "direct" {
			t.Fatalf("got %v, %v", p, err)
		}
	})
	t.Run("interface", func(t *testing.T) {
		r := registry.New[provider]()
		registry.MustRegister(r, "stringer", func(o fmt.Stringer) (provider, error) {
			return &instance{value: o.String()}, nil
		}, nil)
		p, err := r.Create("stringer", time.Second)
		if err != nil || p.Value() != "1s" {
			t.Fatalf("assignable options: %v, %v", p, err)
		}
	})
	t.Run("typed nil", func(t *testing.T) {
		r := registry.New[provider]()
		registry.MustRegister(r, "pointer", func(o *textOptions) (provider, error) {
			if o != nil {
				t.Fatal("expected typed nil")
			}
			return &instance{value: "default"}, nil
		}, nil)
		p, err := r.Create("pointer", (*textOptions)(nil))
		if err != nil || p.Value() != "default" {
			t.Fatalf("typed nil: %v, %v", p, err)
		}
	})
}

type validationError struct{ field string }

func (e *validationError) Error() string { return e.field + " is required" }

func TestConstructorErrors(t *testing.T) {
	r := registry.New[provider]()
	want := &validationError{field: "Text"}
	registry.MustRegister(r, "text", func(o textOptions) (provider, error) {
		return &instance{value: "partial"}, want
	}, func(map[string]any) (textOptions, error) { return textOptions{}, nil })
	for _, options := range []any{textOptions{}, map[string]any{}} {
		p, err := r.Create("TeXt", options)
		var detail *validationError
		if p != nil || !errors.Is(err, want) || !errors.As(err, &detail) || detail != want {
			t.Fatalf("got %v, %v; want zero provider and original error", p, err)
		}
		if errors.Is(err, registry.ErrInvalidOptions) || !strings.Contains(err.Error(), `"TeXt"`) {
			t.Fatalf("constructor error classification/context: %v", err)
		}
	}
}

func TestNamesAndIsolation(t *testing.T) {
	var first registry.Registry[provider]
	second := registry.New[provider]()
	if first.Names() == nil || len(first.Names()) != 0 || first.Has("missing") {
		t.Fatal("unexpected zero-value registry contents")
	}
	for _, name := range []string{"Z", "a", "B", "Vendor.TEXT-2_0", "0"} {
		registry.MustRegister(&first, name, newText, nil)
	}
	want := []string{"0", "a", "b", "vendor.text-2_0", "z"}
	names := first.Names()
	if !slices.Equal(names, want) {
		t.Fatalf("names=%v, want %v", names, want)
	}
	names[0] = "modified"
	registry.MustRegister(&first, "new", newText, nil)
	if !slices.Equal(names[1:], want[1:]) || !slices.Contains(first.Names(), "0") || first.Has("modified") {
		t.Fatal("Names exposed mutable registry state")
	}
	if second.Has("a") || len(second.Names()) != 0 {
		t.Fatal("registry contents leaked between instances")
	}
	registry.MustRegister(second, "a", func(o numberOptions) (provider, error) {
		return &instance{value: fmt.Sprint(o.Number)}, nil
	}, nil)
	p, err := second.Create("a", numberOptions{Number: 7})
	if err != nil || p.Value() != "7" {
		t.Fatalf("isolated factory: %v, %v", p, err)
	}
	if !first.Has("A") || first.Has("aA") {
		t.Fatal("Has did not resolve the case-insensitive name")
	}
}

func TestInvalidNames(t *testing.T) {
	for _, name := range []string{"", " ", " text", "TEXT ", "two words", "x\n", "x\t", "x\x00", ".text", "_text", "-text", "a/b", "a:b", "mémory", "a😀", "K", "ſ"} {
		t.Run(fmt.Sprintf("%q", name), func(t *testing.T) {
			r := registry.New[provider]()
			for _, valid := range []string{"text", "k", "s"} {
				registry.MustRegister(r, valid, newText, nil)
			}
			if err := registry.Register(r, name, newText, nil); !errors.Is(err, registry.ErrInvalidName) {
				t.Fatalf("Register: %v", err)
			}
			p, err := r.Create(name, textOptions{})
			if p != nil || !errors.Is(err, registry.ErrInvalidName) || r.Has(name) || !slices.Equal(r.Names(), []string{"k", "s", "text"}) {
				t.Fatalf("invalid name changed registry or wrong error: %v, %v", p, err)
			}
		})
	}
}

func TestRegistrationErrors(t *testing.T) {
	r := registry.New[provider]()
	var nilFactory func(textOptions) (provider, error)
	if err := registry.Register(r, "nil", nilFactory, nil); !errors.Is(err, registry.ErrInvalidFactory) || r.Has("nil") {
		t.Fatalf("nil factory: %v", err)
	}
	registry.MustRegister(r, "Original", newText, nil)
	err := registry.Register(r, "ORIGINAL", func(numberOptions) (provider, error) {
		t.Fatal("replacement factory invoked")
		return nil, nil
	}, nil)
	if !errors.Is(err, registry.ErrDuplicate) || !strings.Contains(err.Error(), `"ORIGINAL"`) {
		t.Fatalf("duplicate: %v", err)
	}
	if err := registry.Register(r, "oRiGiNaL", nilFactory, nil); !errors.Is(err, registry.ErrInvalidFactory) {
		t.Fatalf("factory validation must precede duplicate detection: %v", err)
	}
	if err := registry.Register(r, " Original", nilFactory, nil); !errors.Is(err, registry.ErrInvalidName) {
		t.Fatalf("name validation must precede factory validation: %v", err)
	}
	p, err := r.Create("oRiGiNaL", textOptions{Text: "preserved"})
	if err != nil || p.Value() != "preserved" {
		t.Fatalf("duplicate replaced original: %v, %v", p, err)
	}
}

func TestUnknownProvider(t *testing.T) {
	var r registry.Registry[int]
	p, err := r.Create("UnKnOwN", struct{}{})
	if p != 0 || !errors.Is(err, registry.ErrNotFound) || !strings.Contains(err.Error(), `"UnKnOwN"`) {
		t.Fatalf("unknown provider: %v, %v", p, err)
	}
}

func TestMustRegisterPanics(t *testing.T) {
	tests := []struct {
		name    string
		factory func(textOptions) (provider, error)
		want    error
	}{
		{"", newText, registry.ErrInvalidName},
		{" Duplicate", newText, registry.ErrInvalidName},
		{"nil", nil, registry.ErrInvalidFactory},
		{"DuPlIcAtE", newText, registry.ErrDuplicate},
	}
	for _, tt := range tests {
		t.Run(tt.want.Error(), func(t *testing.T) {
			r := registry.New[provider]()
			registry.MustRegister(r, "duplicate", newText, nil)
			defer func() {
				err, ok := recover().(error)
				if !ok || !errors.Is(err, tt.want) {
					t.Fatalf("panic=%v, want %v", err, tt.want)
				}
			}()
			registry.MustRegister(r, tt.name, tt.factory, nil)
		})
	}
}

func TestConcurrentOperations(t *testing.T) {
	var r registry.Registry[provider]
	var wg sync.WaitGroup
	var constructed atomic.Int64
	const workers, iterations = 32, 40
	start := make(chan struct{})
	for worker := 0; worker < workers; worker++ {
		wg.Go(func() {
			<-start
			name := fmt.Sprintf("p%02d", worker)
			err := registry.Register(&r, strings.ToUpper(name), func(o textOptions) (provider, error) {
				constructed.Add(1)
				return newText(o)
			}, func(data map[string]any) (textOptions, error) {
				return textOptions{Text: data["text"].(string)}, nil
			})
			if err != nil {
				t.Errorf("Register: %v", err)
				return
			}
			for i := 0; i < iterations; i++ {
				value := strings.ToUpper(name)
				for _, options := range []any{textOptions{Text: value}, map[string]any{"text": value}} {
					p, err := r.Create(name, options)
					if err != nil || p.Value() != value || !r.Has(value) {
						t.Errorf("Create/Has: %v, %v", p, err)
					}
				}
				names := r.Names()
				snapshot := strings.Join(names, ",")
				if !slices.IsSorted(names) || !slices.Contains(names, name) || strings.ToLower(snapshot) != snapshot {
					t.Errorf("invalid concurrent snapshot: %v", names)
				}
				// Also look up names while other goroutines may be registering them.
				p, err := r.Create(fmt.Sprintf("P%02d", (worker+1)%workers), textOptions{})
				if err != nil && (!errors.Is(err, registry.ErrNotFound) || p != nil) {
					t.Errorf("concurrent lookup: %v, %v", p, err)
				}
			}
		})
	}
	close(start)
	wg.Wait()
	if len(r.Names()) != workers || constructed.Load() < workers*iterations*2 {
		t.Fatalf("lost registrations or constructor calls: names=%v, calls=%d", r.Names(), constructed.Load())
	}
}

func TestConcurrentDuplicateRegistration(t *testing.T) {
	r := registry.New[provider]()
	var wg sync.WaitGroup
	var successes atomic.Int64
	variants := []string{"one", "ONE", "One", "oNe", "onE"}
	start := make(chan struct{})
	for i := 0; i < 32; i++ {
		wg.Go(func() {
			<-start
			err := registry.Register(r, variants[i%len(variants)], newText, nil)
			if err == nil {
				successes.Add(1)
			} else if !errors.Is(err, registry.ErrDuplicate) {
				t.Errorf("unexpected registration error: %v", err)
			}
		})
	}
	close(start)
	wg.Wait()
	if successes.Load() != 1 || !slices.Equal(r.Names(), []string{"one"}) {
		t.Fatalf("successes=%d, names=%v", successes.Load(), r.Names())
	}
}

func TestCallbacksCanUseRegistry(t *testing.T) {
	r := registry.New[provider]()
	registry.MustRegister(r, "outer", func(o textOptions) (provider, error) {
		err := registry.Register(r, "inner", newText, nil)
		if err != nil {
			return nil, err
		}
		return r.Create("inner", o)
	}, func(data map[string]any) (textOptions, error) {
		if err := registry.Register(r, "from-decoder", newText, nil); err != nil {
			return textOptions{}, err
		}
		return textOptions{Text: "nested"}, nil
	})
	done := make(chan struct{})
	go func() {
		defer close(done)
		p, err := r.Create("outer", map[string]any{})
		if err != nil || p.Value() != "nested" {
			t.Errorf("reentrant callbacks: %v, %v", p, err)
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("callback blocked on registry lock")
	}
}

func TestBlankImportRegistration(t *testing.T) {
	// This test imports the provider only for its initialization side effect.
	// The module package imports Registry; the provider imports only the module.
	for name, options := range map[string]any{
		"greeting": map[string]any{"message": "hello"},
		"number":   42,
	} {
		p, err := testmodule.New(name, options)
		if err != nil {
			t.Fatalf("init registration for %q: %v", name, err)
		}
		if p.Message() != "hello" && p.Message() != "42" {
			t.Fatalf("unexpected fixture message: %q", p.Message())
		}
	}
}
