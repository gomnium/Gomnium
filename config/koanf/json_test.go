package koanf_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/gomnium/gomnium/config"
	"github.com/gomnium/gomnium/config/koanf"
)

func TestDuplicateJSONKeysRejectWithoutPublication(t *testing.T) {
	const secret = "DUPLICATE_TEST_SECRET_NOT_REAL_24b9"
	for _, tc := range []struct{ name, input string }{
		{"Root", `{"name":"first","name":"second"}`},
		{"Nested", `{"server":{"port":8080,"port":9090}}`},
		{"Escaped", `{"server":{"port":8080,"\u0070ort":9090}}`},
		{"Unicode", `{"plugins":{"é":1,"\u00e9":2}}`},
		{"ArrayObject", `{"plugins":{"workers":[{"port":8080,"port":9090}]}}`},
		{"NestedArrays", `{"plugins":{"workers":[[{"port":8080,"port":9090}]]}}`},
		{"SecretKeyAndValue", `{"plugins":{"` + secret + `":"first","` + secret + `":"` + secret + `"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := koanf.New(koanf.Options{
				Defaults: defaults(),
				Files: []koanf.File{
					{Path: file(t, "first.json", `{"name":"candidate"}`)},
					{Path: file(t, "duplicate.json", tc.input), Optional: true},
				},
				Overrides: map[string]any{"name": "override", "plugins": map[string]any{}},
			})
			if err != nil {
				t.Fatal(err)
			}
			active := settings{Name: "keep", Labels: map[string]string{"own": "keep"}}
			err = p.Load(&active)
			var detail *config.Error
			if !errors.Is(err, config.ErrParse) || !errors.As(err, &detail) || detail.Source != "file[1]" || detail.Field != "" {
				t.Fatalf("wrong duplicate classification: %v", err)
			}
			if strings.Contains(fmt.Sprintf("%+v %#v %v", err, err, errors.Unwrap(err)), secret) {
				t.Fatal("duplicate error exposed source keys/values")
			}
			equal(t, active, settings{Name: "keep", Labels: map[string]string{"own": "keep"}})
		})
	}
}

func TestDuplicateJSONEnvironmentObjects(t *testing.T) {
	for _, input := range []string{
		`{"port":8080,"port":9090}`,
		`{"nested":{"port":8080,"\u0070ort":9090}}`,
		`{"workers":[{"port":8080,"port":9090}]}`,
	} {
		p, err := koanf.New(koanf.Options{
			Env:       map[string]string{"APP_PLUGINS": "plugins"},
			LookupEnv: func(string) (string, bool) { return input, true },
			Overrides: map[string]any{"plugins": map[string]any{}},
		})
		if err != nil {
			t.Fatal(err)
		}
		active := settings{Name: "keep"}
		err = p.Load(&active)
		var detail *config.Error
		if !errors.Is(err, config.ErrDecode) || !errors.As(err, &detail) || detail.Source != "env" || detail.Field != "plugins" {
			t.Fatalf("wrong environment duplicate classification: %v", err)
		}
		equal(t, active, settings{Name: "keep"})
	}
}

func TestJSONKeysAreObjectLocalAndCaseSensitive(t *testing.T) {
	type item struct {
		Port uint64 `koanf:"port"`
	}
	type values struct {
		Name  string            `koanf:"name"`
		Items []item            `koanf:"items"`
		Open  map[string]string `koanf:"open"`
	}
	first := file(t, "first.json", `{"name":"first","items":[{"port":18446744073709551615},{"port":0}],"open":{"Key":"upper","key":"lower"}}`)
	last := file(t, "last.json", `{"name":"last"}`)
	v := load(t, testOptions[values]{Files: []koanf.File{{Path: first}, {Path: last}}})
	equal(t, v.Name, "last")
	equal(t, v.Items, []item{{Port: ^uint64(0)}, {Port: 0}})
	equal(t, v.Open, map[string]string{"Key": "upper", "key": "lower"})
}

func TestJSONDepthBound(t *testing.T) {
	for _, depth := range []int{63, 64} {
		input := `{"plugins":` + strings.Repeat(`{"child":`, depth) + `0` + strings.Repeat(`}`, depth) + `}`
		_, err := loadConfig(testOptions[settings]{Files: []koanf.File{{Path: file(t, "nested.json", input)}}})
		if depth == 63 && err != nil || depth == 64 && !errors.Is(err, config.ErrParse) {
			t.Fatalf("nesting bound at depth %d: %v", depth, err)
		}
	}
}
