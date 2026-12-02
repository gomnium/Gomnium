// Package configtest supplies reusable tests for third-party Config providers.
package configtest

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	"github.com/gomnium/gomnium/config"
)

// Data returns fresh source data for Run. Configure your provider's source with
// these exported Go field names. Providers may use their own tags in other tests.
func Data() map[string]any {
	return map[string]any{"Name": "configured", "Count": 42, "Labels": map[string]string{"source": "fixture"}, "Tags": []string{"one"}}
}

type values struct {
	Name        string
	Count       int
	Labels      map[string]string
	Tags        []string
	Unspecified string
}

// Run exercises the common contract. The factory must return a fresh provider
// configured with Data on every call. It owns source/resource cleanup through
// t.Cleanup. Run also with -race. No file formats, libraries or global defaults
// are assumed. Source-specific semantics belong in the provider's own tests.
func Run(t *testing.T, factory func(*testing.T) config.Provider) {
	t.Helper()
	t.Run("DestinationShape", func(t *testing.T) {
		p := factory(t)
		var typedNil *values
		for _, dst := range []any{nil, typedNil, values{}, new(int), new(*values)} {
			if err := p.Load(dst); !errors.Is(err, config.ErrInvalidType) {
				t.Fatalf("invalid %T destination: %v", dst, err)
			}
		}
	})
	t.Run("FreshValuesAndOwnership", func(t *testing.T) {
		p := factory(t)
		a := values{Name: "stale", Count: -1, Unspecified: "clear me"}
		if err := p.Load(&a); err != nil {
			t.Fatal(err)
		}
		want := values{Name: "configured", Count: 42, Labels: map[string]string{"source": "fixture"}, Tags: []string{"one"}}
		if !reflect.DeepEqual(a, want) {
			t.Fatalf("got %+v; want %+v", a, want)
		}
		a.Labels["source"] = "changed"
		a.Tags[0] = "changed"
		var b values
		if err := p.Load(&b); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(b, want) {
			t.Fatalf("results share mutable state: %+v", b)
		}
	})
	t.Run("FailureAtomicity", func(t *testing.T) {
		p := factory(t)
		dst := struct {
			Name   int
			Count  int
			Labels map[string]string
			Tags   []string
		}{Name: 7, Count: 9, Labels: map[string]string{"keep": "yes"}, Tags: []string{"keep"}}
		before := struct {
			Name   int
			Count  int
			Labels map[string]string
			Tags   []string
		}{Name: 7, Count: 9, Labels: map[string]string{"keep": "yes"}, Tags: []string{"keep"}}
		if err := p.Load(&dst); err == nil {
			t.Fatal("incompatible string-to-int conversion succeeded")
		}
		if !reflect.DeepEqual(dst, before) {
			t.Fatal("failed Load partially changed destination")
		}
	})
	t.Run("ConcurrentLoads", func(t *testing.T) {
		p := factory(t)
		var wg sync.WaitGroup
		for i := 0; i < 8; i++ {
			wg.Go(func() {
				for j := 0; j < 20; j++ {
					var v values
					if err := p.Load(&v); err != nil {
						t.Error(err)
						return
					}
					if v.Name != "configured" || v.Count != 42 || v.Unspecified != "" {
						t.Error("cross-load state contamination")
					}
					v.Labels["own"] = "value"
					v.Tags[0] = "own"
				}
			})
		}
		wg.Wait()
	})
}
