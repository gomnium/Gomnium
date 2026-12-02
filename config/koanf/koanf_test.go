package koanf_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gomnium/gomnium/config"
	"github.com/gomnium/gomnium/config/koanf"
)

type testOptions[T any] struct {
	Defaults  map[string]any
	Files     []koanf.File
	Env       map[string]string
	LookupEnv func(string) (string, bool)
	Overrides map[string]any
	Validate  func(T) error
}

func loadConfig[T any](o testOptions[T]) (T, error) {
	var zero T
	p, err := config.New(koanf.Name, koanf.Options{Defaults: o.Defaults, Files: o.Files, Env: o.Env, LookupEnv: o.LookupEnv, Overrides: o.Overrides})
	if err != nil {
		return zero, err
	}
	return config.Load[T](p, o.Validate)
}

type service struct {
	Port         int           `koanf:"port"`
	MaxOpenConns uint8         `koanf:"max_open_conns"`
	Enabled      bool          `koanf:"enabled"`
	Timeout      time.Duration `koanf:"timeout"`
}
type settings struct {
	Name     string            `koanf:"name"`
	Server   service           `koanf:"server"`
	Tags     []string          `koanf:"tags"`
	Labels   map[string]string `koanf:"labels"`
	Plugins  map[string]any    `koanf:"plugins"`
	Optional *int              `koanf:"optional"`
	Ignored  string            `koanf:"-"`
}

func defaults() map[string]any {
	return map[string]any{"name": "default", "server": map[string]any{"port": 8000, "max_open_conns": 8, "enabled": true, "timeout": time.Minute},
		"tags": []string{"base"}, "labels": map[string]string{"base": "yes"}, "optional": 7}
}
func must[T any](t *testing.T, value T, err error) T {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	return value
}
func load[T any](t *testing.T, options testOptions[T]) T {
	t.Helper()
	v, err := loadConfig(options)
	return must(t, v, err)
}
func equal(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v; want %#v", got, want)
	}
}
func file(t *testing.T, name, text string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	return p
}

// Only the permission-specific subtest is skipped if this filesystem/account
// cannot reproduce denial (for example, root can read a chmod-0000 file).
func deniedFile(t *testing.T, name, text string) string {
	t.Helper()
	p := file(t, name, text)
	if err := os.Chmod(p, 0000); err != nil {
		t.Skipf("cannot reproduce file permission denial: chmod: %v", err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(p, 0600); err != nil {
			t.Errorf("restoring restricted test file permissions: %v", err)
		}
	})
	if _, err := os.ReadFile(p); err == nil {
		t.Skip("cannot reproduce file permission denial: chmod-0000 file is readable")
	} else if !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("probing restricted file: expected permission denial, got %v", err)
	}
	return p
}
func failure[T any](t *testing.T, options testOptions[T], kind error) *config.Error {
	t.Helper()
	value, err := loadConfig(options)
	var zero T
	if !errors.Is(err, kind) || !reflect.DeepEqual(value, zero) {
		t.Fatalf("got %#v, %v; want zero and %v", value, err, kind)
	}
	var detailed *config.Error
	if !errors.As(err, &detailed) {
		t.Fatalf("no structured error: %v", err)
	}
	return detailed
}

func TestDefaultsIndependentLoadsAndOwnership(t *testing.T) {
	o := testOptions[settings]{Defaults: defaults()}
	a := load(t, o)
	b := load(t, o)
	equal(t, a, b)
	equal(t, a.Server.Timeout, time.Minute)
	a.Tags[0] = "changed"
	a.Labels["base"] = "changed"
	*a.Optional = 99
	equal(t, b.Tags, []string{"base"})
	equal(t, b.Labels, map[string]string{"base": "yes"})
	equal(t, *b.Optional, 7)
	equal(t, load(t, o), b)
	equal(t, o.Defaults["tags"], []string{"base"})
	equal(t, load(t, testOptions[settings]{}), settings{})
}

func TestPrecedenceAndExplicitZeroValues(t *testing.T) {
	first := file(t, "first.json", `{"name":"first","server":{"port":9000,"enabled":false},"labels":{"first":"yes"},"tags":["first"]}`)
	last := file(t, "last.toml", `name = "last"
tags = ["last"]
[server]
port = 9001
timeout = "2s"
[labels]
last = "yes"
`)
	o := testOptions[settings]{Defaults: defaults(), Files: []koanf.File{{Path: first}, {Path: last}},
		Env: map[string]string{"GOMNIUM_NAME": "name", "GOMNIUM_SERVICE__PORT": "server.port"},
		LookupEnv: func(name string) (string, bool) {
			return map[string]string{"GOMNIUM_NAME": "env", "GOMNIUM_SERVICE__PORT": "9100"}[name], true
		}}
	v := load(t, o)
	equal(t, v.Name, "env")
	equal(t, v.Server.Port, 9100)
	equal(t, v.Server.Timeout, 2*time.Second)
	equal(t, v.Server.Enabled, false)
	equal(t, v.Tags, []string{"last"})
	equal(t, v.Labels, map[string]string{"base": "yes", "first": "yes", "last": "yes"})
	o.Overrides = map[string]any{"name": "", "server": map[string]any{"port": 0, "enabled": false}, "tags": []string{}}
	v = load(t, o)
	equal(t, v.Name, "")
	equal(t, v.Server.Port, 0)
	equal(t, v.Server.Enabled, false)
	equal(t, v.Tags, []string{})
	// File order is observable, and removal does not retain state from an old load.
	o.Env = nil
	o.Overrides = nil
	o.Files = []koanf.File{{Path: last}, {Path: first}}
	v = load(t, o)
	equal(t, v.Name, "first")
	equal(t, v.Server.Port, 9000)
	o.Files = nil
	equal(t, load(t, o).Name, "default")
}

func TestEnvironmentMappings(t *testing.T) {
	// Setenv owns cleanup of the original value; explicitly unset this fixture
	// so absence is deterministic even in a caller-provided environment.
	t.Setenv("GOMNIUM_TEST_ABSENT_855V25VF", "temporary")
	if err := os.Unsetenv("GOMNIUM_TEST_ABSENT_855V25VF"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOMNIUM_SERVICE__MAX_OPEN_CONNS", "0")
	t.Setenv("GOMNIUM_SERVICE__ENABLED", "false")
	t.Setenv("GOMNIUM_NAME", "")
	t.Setenv("GOMNIUM_TAGS", `[]`)
	t.Setenv("GOMNIUM_UNMAPPED", "not read")
	o := testOptions[settings]{Defaults: defaults(), Env: map[string]string{
		"GOMNIUM_SERVICE__MAX_OPEN_CONNS": "server.max_open_conns", "GOMNIUM_SERVICE__ENABLED": "server.enabled", "GOMNIUM_NAME": "name", "GOMNIUM_TAGS": "tags",
		"GOMNIUM_TEST_ABSENT_855V25VF": "server.port"}}
	v := load(t, o)
	equal(t, v.Server.MaxOpenConns, uint8(0))
	equal(t, v.Server.Enabled, false)
	equal(t, v.Name, "")
	equal(t, v.Tags, []string{})
	equal(t, v.Server.Port, 8000)
	// The loader does not edit process env, and uses exact bindings without a prefix convention.
	equal(t, os.Getenv("GOMNIUM_NAME"), "")
	equal(t, os.Getenv("GOMNIUM_UNMAPPED"), "not read")
	var calls []string
	o.Env = map[string]string{"OTHER_Z": "server.timeout", "OTHER_A": "name"}
	o.LookupEnv = func(name string) (string, bool) {
		calls = append(calls, name)
		if name == "OTHER_A" {
			return "value", true
		}
		return "3s", true
	}
	v = load(t, o)
	equal(t, calls, []string{"OTHER_A", "OTHER_Z"})
	equal(t, v.Name, "value")
	equal(t, v.Server.Timeout, 3*time.Second)
}

func TestEnvironmentConversion(t *testing.T) {
	type schema struct {
		I    int8              `koanf:"i"`
		U    uint64            `koanf:"u"`
		F    float32           `koanf:"f"`
		B    bool              `koanf:"b"`
		D    time.Duration     `koanf:"d"`
		List []int             `koanf:"list"`
		Map  map[string]string `koanf:"map"`
		S    service           `koanf:"s"`
		Ptr  *int              `koanf:"ptr"`
		Open map[string]any    `koanf:"open"`
	}
	values := map[string]string{"I": "-128", "U": "18446744073709551615", "F": "1.25", "B": "true", "D": "5ms", "LIST": "[1,2]", "MAP": `{"one":"yes"}`, "S": `{"port":12}`, "PTR": "42", "OPEN": "raw"}
	o := testOptions[schema]{Env: map[string]string{"I": "i", "U": "u", "F": "f", "B": "b", "D": "d", "LIST": "list", "MAP": "map", "S": "s", "PTR": "ptr", "OPEN": "open.value"}, LookupEnv: func(s string) (string, bool) { v, ok := values[s]; return v, ok }}
	v := load(t, o)
	equal(t, v.I, int8(-128))
	equal(t, v.U, uint64(math.MaxUint64))
	equal(t, v.F, float32(1.25))
	equal(t, v.B, true)
	equal(t, v.D, 5*time.Millisecond)
	equal(t, v.List, []int{1, 2})
	equal(t, v.Map, map[string]string{"one": "yes"})
	equal(t, v.S.Port, 12)
	equal(t, *v.Ptr, 42)
	equal(t, v.Open["value"], "raw")
	for _, tc := range []struct{ name, value string }{{"I", "128"}, {"I", ""}, {"I", "1.0"}, {"I", "1e2"}, {"U", "-1"}, {"U", "18446744073709551616"}, {"F", "1e99"}, {"F", "NaN"}, {"F", "Inf"}, {"F", ""}, {"B", "1"}, {"B", "TRUE"}, {"B", ""}, {"D", ""}, {"D", "123"}, {"LIST", ""}, {"LIST", "1,2"}, {"LIST", "[1] []"}, {"LIST", "null"}, {"MAP", "{} {}"}, {"S", `{"unknown":1}`}, {"PTR", "overflow"}} {
		t.Run(tc.name+"_"+tc.value, func(t *testing.T) {
			previous := values[tc.name]
			values[tc.name] = tc.value
			defer func() { values[tc.name] = previous }()
			failure(t, o, config.ErrDecode)
		})
	}
}

func TestInvalidEnvironmentBindingsBeforeReads(t *testing.T) {
	for _, env := range []map[string]string{{"": "name"}, {"A=B": "name"}, {"N\x00": "name"}, {"A": ""}, {"A": ".name"}, {"A": "server."}, {"A": "server..port"}, {"A": "tags[0]"}, {"A": "name,remain"}, {"A": "name", "B": "name"}, {"A": "server", "B": "server.port"}, {"A": "server.port", "B": "server"}} {
		calls := 0
		err := failure(t, testOptions[settings]{Env: env, LookupEnv: func(string) (string, bool) { calls++; return "", false }}, config.ErrInvalidOptions)
		equal(t, err.Source, "env")
		equal(t, calls, 0)
	}
}

func TestFilesAndErrorClassification(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "absent.json")
	o := testOptions[settings]{Defaults: defaults(), Files: []koanf.File{{Path: missing, Optional: true}}}
	equal(t, load(t, o).Name, "default")
	o.Files[0].Optional = false
	err := failure(t, o, config.ErrRead)
	equal(t, errors.Is(err, fs.ErrNotExist), true)
	equal(t, err.Source, "file[0]")
	for _, f := range []koanf.File{{}, {Path: missing, Format: "ini", Optional: true}, {Path: file(t, "broken.json", `{"name":"secret"`), Optional: true}, {Path: file(t, "broken.toml", "name = 'secret"), Optional: true}, {Path: t.TempDir(), Format: "json", Optional: true}} {
		o.Files = []koanf.File{f}
		kind := config.ErrParse
		if f.Path == "" || f.Format == "ini" {
			kind = config.ErrInvalidOptions
		}
		if f.Format == "json" && f.Optional {
			kind = config.ErrRead
		}
		failure(t, o, kind)
	}
	t.Run("PermissionDeniedOptionalFile", func(t *testing.T) {
		p := deniedFile(t, "restricted.json", `{}`)
		err := failure(t, testOptions[settings]{Files: []koanf.File{{Path: p, Optional: true}}}, config.ErrRead)
		equal(t, errors.Is(err, fs.ErrPermission), true)
	})
	// Format override and case-insensitive format names are explicit, no path scanning.
	p := file(t, "config.txt", `{"name":"selected"}`)
	equal(t, load(t, testOptions[settings]{Files: []koanf.File{{Path: p, Format: "JSON"}}}).Name, "selected")
	equal(t, load(t, testOptions[settings]{Files: []koanf.File{{Path: file(t, "empty.toml", "")}}}), settings{})
}

func TestMalformedJSONAndNulls(t *testing.T) {
	for _, text := range []string{"", `null`, `[]`, `1`, `{} {}`, `{} null`, `{"name":null}`, `{"tags":[null]}`, `{"server.port":1}`, `{"":1}`, `{"a[b]":1}`} {
		err := failure(t, testOptions[settings]{Files: []koanf.File{{Path: file(t, "invalid.json", text)}}}, config.ErrParse)
		equal(t, err.Source, "file[0]")
	}
}

func TestUnknownFieldsCaseAndOpenMaps(t *testing.T) {
	for _, data := range []map[string]any{{"Name": "wrong case"}, {"server": map[string]any{"missing": "secret"}}, {"ignored": "cannot load ignored field"}, {"server": map[string]any{"Port": 1}}} {
		failure(t, testOptions[settings]{Defaults: data}, config.ErrDecode)
	}
	type entry struct {
		Enabled bool `koanf:"enabled"`
	}
	type schema struct {
		Open    map[string]any   `koanf:"open"`
		Entries map[string]entry `koanf:"entries"`
		Name    string
		Lower   string `koanf:"name"`
	}
	v := load(t, testOptions[schema]{Defaults: map[string]any{"Name": "upper", "name": "lower", "open": map[string]any{"custom": []any{true, 17, "value"}, "nested": map[string]any{"anything": false}}, "entries": map[string]any{"one": map[string]any{"enabled": true}}}})
	equal(t, v.Name, "upper")
	equal(t, v.Lower, "lower")
	equal(t, v.Open["custom"], []any{true, 17, "value"})
	equal(t, v.Entries["one"].Enabled, true)
	failure(t, testOptions[schema]{Defaults: map[string]any{"entries": map[string]any{"one": map[string]any{"misspelled": true}}}}, config.ErrDecode)
}

func TestStrictNumbersAndDurations(t *testing.T) {
	type schema struct {
		I    int8          `koanf:"i"`
		U    uint8         `koanf:"u"`
		Big  uint64        `koanf:"big"`
		F    float32       `koanf:"f"`
		D    time.Duration `koanf:"d"`
		Text string        `koanf:"text"`
	}
	v := load(t, testOptions[schema]{Files: []koanf.File{{Path: file(t, "exact.json", `{"i":127,"u":255,"big":18446744073709551615,"f":1.5,"d":"1h"}`)}}})
	equal(t, v.Big, uint64(math.MaxUint64))
	equal(t, v.I, int8(127))
	equal(t, v.U, uint8(255))
	equal(t, v.F, float32(1.5))
	equal(t, v.D, time.Hour)
	for _, data := range []map[string]any{{"i": 128}, {"i": float64(1)}, {"i": 1.5}, {"i": true}, {"i": "1"}, {"i": uint64(math.MaxUint64)}, {"u": -1}, {"u": 256}, {"big": json.Number("18446744073709551616")}, {"f": math.MaxFloat64}, {"f": json.Number("1e999")}, {"f": "1.2"}, {"d": 123}, {"d": "bad fixture secret"}, {"text": 123}, {"text": json.Number("123")}} {
		failure(t, testOptions[schema]{Defaults: data}, config.ErrDecode)
	}
	// Named numeric types and finite native floats keep their meaning.
	type port int16
	equal(t, load(t, testOptions[struct{ Port port }]{Defaults: map[string]any{"Port": int64(123)}}).Port, port(123))
	equal(t, load(t, testOptions[schema]{Defaults: map[string]any{"f": float64(1.25)}}).F, float32(1.25))
}

func TestInvalidSourceDataAndCycles(t *testing.T) {
	cycle := map[string]any{}
	cycle["next"] = cycle
	for _, data := range []map[string]any{{"name": nil}, {"name": (*string)(nil)}, {"tags": []string(nil)}, {"labels": map[string]string(nil)}, {"labels": map[int]string{1: "one"}}, {"name": func() {}}, {"name": make(chan int)}, {"name": complex(1, 1)}, {"name": struct{}{}}, {"name": uintptr(1)}, {"name": [1]int{1}}, {"name": math.NaN()}, {"name": math.Inf(1)}, {"bad.key": 1}, cycle} {
		failure(t, testOptions[settings]{Defaults: data}, config.ErrInvalidOptions)
		failure(t, testOptions[settings]{Overrides: data}, config.ErrInvalidOptions)
	}
}

func invalidType[T any](t *testing.T) {
	t.Helper()
	called := false
	failure(t, testOptions[T]{Env: map[string]string{"DO_NOT_READ": "name"}, LookupEnv: func(string) (string, bool) { called = true; return "", false }, Validate: func(T) error { called = true; return nil }}, config.ErrInvalidType)
	equal(t, called, false)
}
func TestInvalidSchemaTypesBeforeIO(t *testing.T) {
	invalidType[any](t)
	invalidType[*settings](t)
	invalidType[int](t)
	invalidType[[]string](t)
	invalidType[map[string]any](t)
	invalidType[struct{ F func() }](t)
	invalidType[struct{ C chan int }](t)
	invalidType[struct{ C complex128 }](t)
	invalidType[struct{ M map[int]string }](t)
	invalidType[struct{ A [1]string }](t)
	invalidType[struct{ V any }](t)
	invalidType[struct{ V map[string]fmt.Stringer }](t)
	invalidType[struct {
		A int    `koanf:"same"`
		B string `koanf:"same"`
	}](t)
	invalidType[struct {
		A int `koanf:"a.b"`
	}](t)
	invalidType[struct {
		A int `koanf:",squash"`
	}](t)
	type node struct {
		N    int   `koanf:"n"`
		Next *node `koanf:"next"`
	}
	v := load(t, testOptions[node]{Defaults: map[string]any{"next": map[string]any{"n": 3}}})
	equal(t, v.Next.N, 3)
	type private struct {
		hidden func()
		Name   string
	}
	equal(t, load(t, testOptions[private]{Defaults: map[string]any{"Name": "visible"}}).Name, "visible")
}

func TestMergeConflictListAndEmptyMapSemantics(t *testing.T) {
	type schema struct {
		Open map[string]any `koanf:"open"`
	}
	o := testOptions[schema]{Defaults: map[string]any{"open": map[string]any{"v": "scalar", "list": []int{1, 2}, "retain": map[string]string{"one": "yes"}}},
		Overrides: map[string]any{"open": map[string]any{"v": map[string]any{"child": true}, "list": []int{}, "retain": map[string]any{}}}}
	v := load(t, o)
	equal(t, v.Open["v"], map[string]any{"child": true})
	equal(t, v.Open["list"], []any{})
	equal(t, v.Open["retain"], map[string]any{"one": "yes"})
	o.Defaults = o.Overrides
	o.Overrides = map[string]any{"open": map[string]any{"v": "replacement"}}
	equal(t, load(t, o).Open["v"], "replacement")
	failure(t, testOptions[settings]{Defaults: defaults(), Overrides: map[string]any{"server": "wrong shape"}}, config.ErrDecode)
}

func TestValidationFailureAtomicityAndSecretSafeErrors(t *testing.T) {
	active := load(t, testOptions[settings]{Defaults: defaults()})
	original := load(t, testOptions[settings]{Defaults: defaults()})
	o := testOptions[settings]{Defaults: defaults(), Validate: func(v settings) error { v.Labels["base"] = "candidate"; return config.Invalid("Server.Port") }}
	err := failure(t, o, config.ErrValidation)
	equal(t, err.Field, "Server.Port")
	equal(t, active, original)
	o.Validate = func(v settings) error {
		if v.Server.Port != 8000 {
			t.Error("validator ran before decode")
		}
		return nil
	}
	equal(t, load(t, o).Server.Port, 8000)
	const secret = "CONFIG_TEST_SECRET_8f75_not_a_real_credential"
	for _, options := range []testOptions[settings]{
		{Defaults: map[string]any{"server": map[string]any{"port": secret}}},
		{Files: []koanf.File{{Path: file(t, "secret.toml", `name = "`+secret)}}},
		{Files: []koanf.File{{Path: file(t, "secret.json", `{"name":"`+secret+`", broken}`)}}},
		{Files: []koanf.File{{Path: filepath.Join(t.TempDir(), secret+".json")}}},
		{Validate: func(settings) error { return errors.New(secret) }},
		{Validate: func(settings) error { return fmt.Errorf("wrapped: %w", config.Invalid(secret)) }},
	} {
		_, err := loadConfig(options)
		if err == nil {
			t.Fatal("expected failure")
		}
		for _, message := range []string{err.Error(), fmt.Sprintf("%+v", err), fmt.Sprintf("%#v", err), fmt.Sprint(errors.Unwrap(err))} {
			if strings.Contains(message, secret) {
				t.Fatal("secret in returned diagnostic")
			}
		}
	}
	called := false
	o.Defaults = map[string]any{"server": map[string]any{"port": "wrong"}}
	o.Validate = func(settings) error { called = true; return nil }
	failure(t, o, config.ErrDecode)
	equal(t, called, false)
	candidate, errLoad := loadConfig(o)
	if errLoad == nil {
		active = candidate
	}
	equal(t, active, original)
}

func TestConcurrentLoads(t *testing.T) {
	o := testOptions[settings]{Defaults: defaults(), Env: map[string]string{"APP_PORT": "server.port"}, LookupEnv: func(string) (string, bool) { return "1234", true }}
	var wg sync.WaitGroup
	for n := 0; n < 16; n++ {
		wg.Go(func() {
			for i := 0; i < 20; i++ {
				v, err := loadConfig(o)
				if err != nil {
					t.Error(err)
					return
				}
				if v.Server.Port != 1234 {
					t.Error("state contamination")
				}
				v.Labels["own"] = "value"
				v.Tags[0] = "own"
			}
		})
	}
	wg.Wait()
	equal(t, o.Defaults["tags"], []string{"base"})
	equal(t, len(o.Defaults["labels"].(map[string]string)), 1)
}

func TestMappedObjectsMergeBeforeOverridesAndSchemaPaths(t *testing.T) {
	type schema struct {
		Server *service          `koanf:"server"`
		Labels map[string]string `koanf:"labels"`
		Open   map[string]any    `koanf:"open"`
		Skip   int               `koanf:"-"`
		hidden string
	}
	o := testOptions[schema]{Defaults: map[string]any{"server": map[string]any{"port": 8000, "timeout": time.Hour, "enabled": true}, "labels": map[string]string{"base": "yes"}},
		Env: map[string]string{"APP_SERVER": "server", "APP_LABELS": "labels", "APP_OPEN": "open.dynamic.nested"},
		LookupEnv: func(s string) (string, bool) {
			return map[string]string{"APP_SERVER": `{"port":9000,"enabled":false}`, "APP_LABELS": `{"new":"yes"}`, "APP_OPEN": "literal"}[s], true
		},
		Overrides: map[string]any{"server": map[string]any{"port": 0}}}
	v := load(t, o)
	equal(t, v.Server.Port, 0)
	equal(t, v.Server.Enabled, false)
	equal(t, v.Server.Timeout, time.Hour)
	equal(t, v.Labels, map[string]string{"base": "yes", "new": "yes"})
	equal(t, v.Open, map[string]any{"dynamic": map[string]any{"nested": "literal"}})
	for _, path := range []string{"missing", "server.missing", "labels.entry.nested", "server.port.extra", "Skip", "hidden"} {
		o.Env = map[string]string{"NEVER_READ": path}
		o.LookupEnv = func(string) (string, bool) { t.Fatal("read env for invalid schema binding"); return "", false }
		failure(t, o, config.ErrInvalidOptions)
	}
	type nested struct {
		Entries map[string]*service `koanf:"entries"`
	}
	equal(t, load(t, testOptions[nested]{Env: map[string]string{"PORT": "entries.named.port"}, LookupEnv: func(string) (string, bool) { return "42", true }}).Entries["named"].Port, 42)
}

type pointerCycle *pointerCycle

type customDecode struct {
	N int `koanf:"n"`
}

func (*customDecode) UnmarshalMapstructure(any) error {
	panic("automatic custom decoding must be disabled")
}

func TestPointerCycleAndCustomUnmarshalPolicy(t *testing.T) {
	invalidType[struct{ Cycle pointerCycle }](t)
	type schema struct {
		Value customDecode `koanf:"value"`
	}
	equal(t, load(t, testOptions[schema]{Defaults: map[string]any{"value": map[string]any{"n": 3}}}).Value.N, 3)
}

func FuzzLoadJSON(f *testing.F) {
	for _, seed := range []string{`{}`, `{"name":"a","server":{"port":10,"timeout":"1s"}}`, `{"tags":[],"plugins":{"arbitrary":true}}`, `{"server":{"port":1.5}}`, `{"server":null}`, `[]`, `{"server":{"port":18446744073709551615}}`, `{} {}`, `{"server":{"port":8080,"\u0070ort":9090}}`, `{"plugins":{"workers":[{"port":8080,"port":9090}]}}`} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, content string) {
		if len(content) > 4096 {
			return
		}
		options := testOptions[settings]{Defaults: defaults(), Files: []koanf.File{{Path: file(t, "fuzz.json", content)}}, Validate: func(v settings) error {
			if v.Server.Port < 0 {
				return config.Invalid("Server.Port")
			}
			return nil
		}}
		first, err := loadConfig(options)
		if err != nil {
			equal(t, first, settings{})
			return
		}
		second, err := loadConfig(options)
		if err != nil {
			t.Fatal("repeat load changed result")
		}
		equal(t, first, second)
	})
}

func TestExactUntaggedEnvironmentNamesAndOpenMapOwnership(t *testing.T) {
	type plain struct{ Port int }
	equal(t, load(t, testOptions[plain]{Env: map[string]string{"APP_PORT": "Port"}, LookupEnv: func(string) (string, bool) { return "42", true }}).Port, 42)
	failure(t, testOptions[plain]{Env: map[string]string{"APP_PORT": "port"}}, config.ErrInvalidOptions)
	o := testOptions[settings]{Defaults: map[string]any{"plugins": map[string]any{"nested": map[string]any{"values": []int{1, 2}}}}}
	first, second := load(t, o), load(t, o)
	first.Plugins["nested"].(map[string]any)["values"].([]any)[0] = 999
	equal(t, second.Plugins["nested"].(map[string]any)["values"], []any{1, 2})
	equal(t, load(t, o), second)
	// Decoding applies to the final merged value, not an overwritten lower scalar.
	equal(t, load(t, testOptions[settings]{Defaults: map[string]any{"server": "lower scalar"}, Overrides: map[string]any{"server": map[string]any{"port": 12}}}).Server.Port, 12)
}

func TestFileSchemaAndDuplicateDefinitions(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		kind       error
	}{
		{"unknown.json", `{"server":{"missing":"fixture"}}`, config.ErrDecode},
		{"unknown.toml", "[server]\nmissing = 'fixture'\n", config.ErrDecode},
		{"float.toml", "[server]\nport = 1.0\n", config.ErrDecode},
		{"date.toml", "[plugins]\ndate = 2026-10-27\n", config.ErrParse},
		{"literal.toml", "'server.port' = 42\n", config.ErrParse},
		{"duplicate.toml", "name = 'first'\nname = 'last'\n", config.ErrParse},
		{"duplicate.json", `{"name":"first","name":"last"}`, config.ErrParse},
	} {
		failure(t, testOptions[settings]{Files: []koanf.File{{Path: file(t, tc.name, tc.text)}}}, tc.kind)
	}
	const secret = "CONFIG_TEST_ENV_SECRET_45b6"
	for _, path := range []string{"server.port", "server.timeout"} {
		err := failure(t, testOptions[settings]{Env: map[string]string{"GOMNIUM_TEST": "" + path}, LookupEnv: func(string) (string, bool) { return secret, true }}, config.ErrDecode)
		equal(t, err.Source, "env")
		equal(t, err.Field, path)
		if strings.Contains(err.Error(), secret) {
			t.Fatal("environment value in error")
		}
	}
}

func TestClosedStructsWithinLists(t *testing.T) {
	type worker struct {
		Limit uint8 `koanf:"limit"`
	}
	type schema struct {
		Workers []worker `koanf:"workers"`
	}
	o := testOptions[schema]{Defaults: map[string]any{"workers": []map[string]any{{"limit": 1}, {"limit": 2}}}}
	equal(t, load(t, o).Workers, []worker{{1}, {2}})
	o.Env = map[string]string{"APP_WORKERS": "workers"}
	o.LookupEnv = func(string) (string, bool) { return `[{"limit":3}]`, true }
	equal(t, load(t, o).Workers, []worker{{3}})
	for _, text := range []string{`{"workers":[{"limti":1}]}`, `{"workers":[{"limit":256}]}`} {
		err := failure(t, testOptions[schema]{Files: []koanf.File{{Path: file(t, "workers.json", text)}}}, config.ErrDecode)
		equal(t, err.Field, "workers") // Report the safe schema parent, not input data.
	}
}
