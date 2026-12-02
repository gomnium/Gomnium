package koanf_test

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gomnium/gomnium/config"
	"github.com/gomnium/gomnium/config/koanf"
)

func TestYAMLFormatsAndLayering(t *testing.T) {
	content := "name: yaml\nserver:\n  port: 9000\n  enabled: false\n  timeout: 2s\ntags: [yaml]\nlabels: {yaml: yes}\n"
	for _, selected := range []struct{ name, format string }{
		{"app.yaml", ""}, {"app.yml", ""}, {"app.YAML", ""}, {"app", "yaml"}, {"other.txt", "YmL"}, {"other", "YAML"},
	} {
		t.Run(selected.name+selected.format, func(t *testing.T) {
			o := testOptions[settings]{Defaults: defaults(), Files: []koanf.File{{Path: file(t, selected.name, content), Format: selected.format}}}
			v := load(t, o)
			equal(t, v.Name, "yaml")
			equal(t, v.Server.Port, 9000)
			equal(t, v.Server.Enabled, false)
			equal(t, v.Server.Timeout, 2*time.Second)
			equal(t, v.Labels, map[string]string{"base": "yes", "yaml": "yes"})
			equal(t, v.Tags, []string{"yaml"})
			o.Env = map[string]string{"APP_NAME": "name", "APP_PORT": "server.port"}
			o.LookupEnv = func(name string) (string, bool) {
				return map[string]string{"APP_NAME": "env", "APP_PORT": "9100"}[name], true
			}
			v = load(t, o)
			equal(t, v.Name, "env")
			equal(t, v.Server.Port, 9100)
			o.Overrides = map[string]any{"name": "", "server": map[string]any{"port": 0}, "tags": []string{}}
			v = load(t, o)
			equal(t, v.Name, "")
			equal(t, v.Server.Port, 0)
			equal(t, v.Tags, []string{})
		})
	}
	files := []koanf.File{
		{Path: file(t, "first.json", `{"name":"json","labels":{"json":"yes"}}`)},
		{Path: file(t, "second.toml", "name = 'toml'\n[labels]\ntoml = 'yes'\n")},
		{Path: file(t, "last.yml", content)},
	}
	v := load(t, testOptions[settings]{Defaults: defaults(), Files: files})
	equal(t, v.Name, "yaml")
	equal(t, v.Labels, map[string]string{"base": "yes", "json": "yes", "toml": "yes", "yaml": "yes"})
	files[0], files[2] = files[2], files[0]
	equal(t, load(t, testOptions[settings]{Files: files}).Name, "json")
}

func TestYAMLFailuresAreAtomicAndRedacted(t *testing.T) {
	const secret = "YAML_TEST_SECRET_NOT_REAL_906f"
	for _, tc := range []struct {
		content string
		kind    error
	}{
		{"", config.ErrParse}, {"null", config.ErrParse}, {"[]", config.ErrParse}, {"42", config.ErrParse},
		{"name: [" + secret, config.ErrParse}, {"name: first\nname: " + secret, config.ErrParse},
		{"name: first\n---\nname: " + secret, config.ErrParse}, {"{}\n---", config.ErrParse}, {"{}\n---\n[", config.ErrParse},
		{"42: " + secret, config.ErrParse}, {"labels: {42: x}", config.ErrParse}, {"plugins: {nested: {42: x}}", config.ErrParse},
		{"server: {missing: " + secret + "}", config.ErrDecode}, {"server: {port: '42'}", config.ErrDecode},
		{"server: {port: 1.5}", config.ErrDecode}, {"name: [a,b]", config.ErrDecode}, {"server: {max_open_conns: 256}", config.ErrDecode},
		{"plugins: {n: .nan}", config.ErrParse}, {"plugins: {n: .inf}", config.ErrParse}, {"plugins: {n: -.inf}", config.ErrParse},
		{"name: null", config.ErrParse}, {"tags: [null]", config.ErrParse}, {"plugins: {a: null}", config.ErrParse},
	} {
		t.Run(tc.content, func(t *testing.T) {
			p, err := koanf.New(koanf.Options{Files: []koanf.File{
				{Path: file(t, "valid.json", `{"name":"partially merged"}`)},
				{Path: file(t, "bad.yaml", tc.content), Optional: true},
			}})
			if err != nil {
				t.Fatal(err)
			}
			active := settings{Name: "keep", Labels: map[string]string{"keep": "value"}}
			err = p.Load(&active)
			if !errors.Is(err, tc.kind) || strings.Contains(fmt.Sprintf("%#v %+v", err, err), secret) {
				t.Fatalf("unsafe/wrong error: %v", err)
			}
			equal(t, active, settings{Name: "keep", Labels: map[string]string{"keep": "value"}})
		})
	}
}

// A private representation exposes reflection-copy bugs in intermediate maps.
type endpoint struct{ host string }

func (e *endpoint) UnmarshalText(text []byte) error {
	if !strings.HasPrefix(string(text), "https://") {
		return fmt.Errorf("invalid endpoint %q", text) // Must never escape Config.
	}
	e.host = strings.TrimPrefix(string(text), "https://")
	return nil
}

type namedPort uint16
type namedText string
type namedBool bool
type namedFloat float32

type mode string

type textFloat float64

func (f *textFloat) UnmarshalText(text []byte) error {
	n, err := strconv.ParseFloat(string(text), 64)
	*f = textFloat(n)
	return err
}

func (m *mode) UnmarshalText(text []byte) error {
	if string(text) != "fast" && string(text) != "safe" {
		return errors.New("unsupported mode: " + string(text))
	}
	*m = mode(text)
	return nil
}

func TestNamedPrimitiveTextUnmarshaler(t *testing.T) {
	type values struct {
		Mode mode `koanf:"mode"`
	}
	equal(t, load(t, testOptions[values]{Defaults: map[string]any{"mode": "safe"}}).Mode, mode("safe"))
	equal(t, load(t, testOptions[values]{Env: map[string]string{"MODE": "mode"}, LookupEnv: func(string) (string, bool) { return "fast", true }}).Mode, mode("fast"))
	failure(t, testOptions[values]{Defaults: map[string]any{"mode": "unknown"}}, config.ErrDecode)
	failure(t, testOptions[values]{Files: []koanf.File{{Path: file(t, "mode.json", `{"mode":42}`)}}}, config.ErrDecode)
	// A custom numeric text decoder cannot bypass the finite-float policy.
	type number struct{ Value textFloat }
	equal(t, load(t, testOptions[number]{Defaults: map[string]any{"Value": "1.25"}}).Value, textFloat(1.25))
	for _, text := range []string{"NaN", "Inf", "-Inf", "1e999"} {
		failure(t, testOptions[number]{Defaults: map[string]any{"Value": text}}, config.ErrDecode)
	}
}

type textSettings struct {
	When     time.Time            `koanf:"when"`
	Optional *time.Time           `koanf:"optional"`
	Endpoint *endpoint            `koanf:"endpoint"`
	List     []endpoint           `koanf:"list"`
	Map      map[string]time.Time `koanf:"map"`
	Port     namedPort            `koanf:"port"`
	Name     namedText            `koanf:"name"`
	Enabled  namedBool            `koanf:"enabled"`
	Ratio    namedFloat           `koanf:"ratio"`
}

func TestTextTypesFilesEnvironmentAndOwnership(t *testing.T) {
	const stamp = "2026-10-27T12:34:56.123456789+02:00"
	want, err := time.Parse(time.RFC3339Nano, stamp)
	if err != nil {
		t.Fatal(err)
	}
	for _, selected := range []struct{ name, content string }{
		{"types.json", `{"when":"` + stamp + `","optional":"` + stamp + `","endpoint":"https://example.test","list":["https://one.test"],"map":{"first":"` + stamp + `"},"port":65535,"name":"name","enabled":false,"ratio":1.25}`},
		{"types.yaml", "when: " + stamp + "\noptional: '" + stamp + "'\nendpoint: https://example.test\nlist: [https://one.test]\nmap: {first: '" + stamp + "'}\nport: 65535\nname: name\nenabled: false\nratio: 1.25\n"},
		{"types.toml", "when = " + stamp + "\noptional = '" + stamp + "'\nendpoint = 'https://example.test'\nlist = ['https://one.test']\nport = 65535\nname = 'name'\nenabled = false\nratio = 1.25\n[map]\nfirst = '" + stamp + "'\n"},
	} {
		t.Run(selected.name, func(t *testing.T) {
			o := testOptions[textSettings]{Files: []koanf.File{{Path: file(t, selected.name, selected.content)}}}
			v := load(t, o)
			if !v.When.Equal(want) || !v.Optional.Equal(want) || !v.Map["first"].Equal(want) {
				t.Fatalf("timestamps changed: %+v", v)
			}
			equal(t, v.Endpoint.host, "example.test")
			equal(t, v.List[0].host, "one.test")
			equal(t, v.Port, namedPort(65535))
			equal(t, v.Name, namedText("name"))
			equal(t, v.Enabled, namedBool(false))
			equal(t, v.Ratio, namedFloat(1.25))
			o.Env = map[string]string{"WHEN": "when", "ENDPOINT": "endpoint", "PORT": "port", "BOOL": "enabled", "RATIO": "ratio", "NAME": "name"}
			values := map[string]string{"WHEN": stamp, "ENDPOINT": "https://env.test", "PORT": "0", "BOOL": "true", "RATIO": "2.5", "NAME": ""}
			o.LookupEnv = func(name string) (string, bool) { value, ok := values[name]; return value, ok }
			v = load(t, o)
			equal(t, v.Endpoint.host, "env.test")
			equal(t, v.Port, namedPort(0))
			equal(t, v.Enabled, namedBool(true))
			equal(t, v.Ratio, namedFloat(2.5))
			equal(t, v.Name, namedText(""))
			v.Endpoint.host = "mutated"
			v.List[0].host = "mutated"
			equal(t, load(t, o).Endpoint.host, "env.test")
			equal(t, load(t, o).List[0].host, "one.test")
		})
	}
	equal(t, load(t, testOptions[textSettings]{Defaults: map[string]any{"when": want}}).When, want)
	// Named primitives also remain supported without environment conversion.
	equal(t, load(t, testOptions[textSettings]{Defaults: map[string]any{"port": namedPort(12), "name": namedText("ok"), "enabled": namedBool(true), "ratio": namedFloat(2)}}).Port, namedPort(12))
}

func TestTextTypeFailuresStayStrict(t *testing.T) {
	const secret = "TEXT_TEST_SECRET_NOT_REAL_447b"
	for _, data := range []map[string]any{
		{"when": "2026-10-27"}, {"when": 42}, {"when": map[string]any{}}, {"endpoint": secret},
		{"endpoint": 42}, {"endpoint": map[string]any{"host": secret}}, {"port": "42"}, {"port": 65536},
		{"ratio": "1.2"}, {"enabled": "true"}, {"name": 42},
	} {
		err := failure(t, testOptions[textSettings]{Defaults: data}, config.ErrDecode)
		if strings.Contains(fmt.Sprintf("%+v %#v", err, err), secret) {
			t.Fatal("text hook error leaked")
		}
	}
	for _, target := range []string{"when", "endpoint"} {
		err := failure(t, testOptions[textSettings]{Env: map[string]string{"SECRET": target}, LookupEnv: func(string) (string, bool) { return secret, true }, Overrides: map[string]any{target: "https://override.test"}}, config.ErrDecode)
		equal(t, err.Source, "env")
		if strings.Contains(err.Error(), secret) {
			t.Fatal("text env error leaked")
		}
	}
	for _, content := range []string{`{"endpoint":42}`, `{"when":42}`} {
		failure(t, testOptions[textSettings]{Files: []koanf.File{{Path: file(t, "numeric.json", content)}}}, config.ErrDecode)
	}
}

func TestYAMLNativeTimestampPolicy(t *testing.T) {
	type values struct {
		When time.Time `koanf:"when"`
	}
	// YAML's native date scalar becomes a time.Time at midnight UTC. Quoted
	// dates remain text and must satisfy the explicit RFC3339 contract.
	v := load(t, testOptions[values]{Files: []koanf.File{{Path: file(t, "native.yaml", "when: 2026-10-27")}}})
	equal(t, v.When, time.Date(2026, 10, 27, 0, 0, 0, 0, time.UTC))
	failure(t, testOptions[values]{Files: []koanf.File{{Path: file(t, "quoted.yaml", "when: '2026-10-27'")}}}, config.ErrDecode)
}

func TestReadErrorsDoNotPublish(t *testing.T) {
	for _, tc := range []struct {
		name string
		path func(*testing.T) string
		kind error
	}{
		{"Missing", func(t *testing.T) string { return filepath.Join(t.TempDir(), "missing.yaml") }, fs.ErrNotExist},
		{"PermissionDenied", func(t *testing.T) string { return deniedFile(t, "denied.yaml", "name: inaccessible") }, fs.ErrPermission},
		{"Directory", func(t *testing.T) string { return t.TempDir() }, config.ErrRead},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := tc.path(t)
			p, err := koanf.New(koanf.Options{Files: []koanf.File{
				{Path: file(t, "first.json", `{"name":"candidate"}`)},
				{Path: path, Format: "yaml"},
			}})
			if err != nil {
				t.Fatal(err)
			}
			n := 9
			active := settings{Name: "keep", Optional: &n, Labels: map[string]string{"own": "keep"}}
			if err := p.Load(&active); !errors.Is(err, config.ErrRead) || !errors.Is(err, tc.kind) {
				t.Fatalf("wrong read classification: %v", err)
			}
			if active.Name != "keep" || active.Optional != &n || *active.Optional != 9 || active.Labels["own"] != "keep" {
				t.Fatal("read failure partially published")
			}
		})
	}
}

func TestAutomaticEnvironmentIsSchemaBounded(t *testing.T) {
	values := map[string]string{"GOMNIUM_NAME": "", "GOMNIUM_SERVER__PORT": "42", "GOMNIUM_SERVER__MAX_OPEN_CONNS": "0", "GOMNIUM_SERVER__ENABLED": "false", "GOMNIUM_TAGS": "[]", "GOMNIUM_LABELS": `{"env":"yes"}`}
	var calls []string
	p, err := koanf.New(koanf.Options{Defaults: defaults(), EnvPrefix: "GOMNIUM", LookupEnv: func(name string) (string, bool) {
		calls = append(calls, name)
		if name == "GOMNIUM_IGNORED" || name == "GOMNIUM_LABELS__secret" || name == "GOMNIUM_SERVER_PORT" {
			t.Fatalf("unknown/ambiguous variable read: %s", name)
		}
		v, ok := values[name]
		return v, ok
	}})
	if err != nil || len(calls) != 0 {
		t.Fatalf("New read environment: %v", err)
	}
	v, err := config.Load[settings](p, nil)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, v.Name, "")
	equal(t, v.Server.Port, 42)
	equal(t, v.Server.MaxOpenConns, uint8(0))
	equal(t, v.Server.Enabled, false)
	equal(t, v.Tags, []string{})
	equal(t, v.Labels, map[string]string{"base": "yes", "env": "yes"})
	if !slices.IsSorted(calls) {
		t.Fatal("environment reads not deterministic")
	}
	values["GOMNIUM_SERVER__PORT"] = "43"
	v, err = config.Load[settings](p, nil)
	if err != nil || v.Server.Port != 43 {
		t.Fatalf("environment was cached: %+v %v", v, err)
	}
	values["GOMNIUM_SERVER__PORT"] = ""
	if _, err := config.Load[settings](p, nil); !errors.Is(err, config.ErrDecode) {
		t.Fatal(err)
	}
	// Dynamic options use the same opt-in setting.
	t.Setenv("CONFIG_PREFIX_TEST_PORT", "17")
	p, err = config.New(koanf.Name, map[string]any{"env_prefix": "CONFIG_PREFIX_TEST_"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := config.Load[struct{ Port int }](p, nil)
	if err != nil || got.Port != 17 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestExplicitMappingsSuppressAutomaticOverlaps(t *testing.T) {
	for _, mapping := range []map[string]string{{"EXPLICIT": "server.port"}, {"EXPLICIT": "server"}, {"EXPLICIT": "labels.entry"}} {
		p, err := koanf.New(koanf.Options{Defaults: defaults(), EnvPrefix: "APP_", Env: mapping, LookupEnv: func(name string) (string, bool) {
			path := mapping["EXPLICIT"]
			if name == "APP_SERVER__PORT" && strings.HasPrefix(path, "server") || name == "APP_LABELS" && path == "labels.entry" {
				t.Fatalf("suppressed auto variable read: %s", name)
			}
			return "", false // An absent explicit binding still suppresses auto.
		}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := config.Load[settings](p, nil); err != nil {
			t.Fatal(err)
		}
	}
	p, err := koanf.New(koanf.Options{Defaults: defaults(), EnvPrefix: "APP_", Env: map[string]string{"OTHER": "server.port"}, LookupEnv: func(name string) (string, bool) { return "51", name == "OTHER" }})
	if err != nil {
		t.Fatal(err)
	}
	v, err := config.Load[settings](p, nil)
	if err != nil || v.Server.Port != 51 {
		t.Fatalf("%+v %v", v, err)
	}
}

func TestAutomaticEnvironmentCollisionsBeforeIO(t *testing.T) {
	for _, dst := range []any{
		&struct {
			A int `koanf:"port"`
			B int `koanf:"PORT"`
		}{},
		&struct {
			A int `koanf:"a__b"`
		}{},
		&struct {
			A int `koanf:"non-ascii-ñ"`
		}{},
	} {
		p, err := koanf.New(koanf.Options{EnvPrefix: "APP_", Files: []koanf.File{{Path: "never-read.json"}}, LookupEnv: func(string) (string, bool) { t.Fatal("read env before ambiguity check"); return "", false }})
		if err != nil {
			t.Fatal(err)
		}
		if err := p.Load(dst); !errors.Is(err, config.ErrInvalidOptions) {
			t.Fatalf("got %v", err)
		}
	}
	for _, prefix := range []string{"bad=", "bad\x00"} {
		if p, err := koanf.New(koanf.Options{EnvPrefix: prefix}); p != nil || !errors.Is(err, config.ErrInvalidOptions) {
			t.Fatalf("%v %v", p, err)
		}
	}
	p, err := koanf.New(koanf.Options{EnvPrefix: "APP_", Env: map[string]string{"APP_NAME": "server.port"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := config.Load[settings](p, nil); !errors.Is(err, config.ErrInvalidOptions) {
		t.Fatal(err)
	}
}

func TestAutomaticEnvironmentRecursiveAndTextTypes(t *testing.T) {
	type node struct {
		Name string `koanf:"name"`
		Next *node  `koanf:"next"`
	}
	var names []string
	p, err := koanf.New(koanf.Options{EnvPrefix: "APP_", LookupEnv: func(name string) (string, bool) { names = append(names, name); return "one", true }})
	if err != nil {
		t.Fatal(err)
	}
	v, err := config.Load[node](p, nil)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, names, []string{"APP_NAME"})
	equal(t, v, node{Name: "one"})
	p, err = koanf.New(koanf.Options{EnvPrefix: "APP_", LookupEnv: func(name string) (string, bool) { return "https://auto.test", name == "APP_ENDPOINT" }})
	if err != nil {
		t.Fatal(err)
	}
	text, err := config.Load[textSettings](p, nil)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, text.Endpoint.host, "auto.test")
}

func TestConcurrentPrefixYAMLAndTextLoads(t *testing.T) {
	p, err := koanf.New(koanf.Options{Files: []koanf.File{{Path: file(t, "concurrent.yaml", "endpoint: https://yaml.test\nlist: [https://list.test]\n")}}, EnvPrefix: "APP_", LookupEnv: func(name string) (string, bool) { return "https://env.test", name == "APP_ENDPOINT" }})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Go(func() {
			for j := 0; j < 20; j++ {
				v, err := config.Load[textSettings](p, nil)
				if err != nil {
					t.Error(err)
					return
				}
				if v.Endpoint.host != "env.test" || v.List[0].host != "list.test" {
					t.Error("load state leaked")
				}
				v.Endpoint.host = "own"
				v.List[0].host = "own"
			}
		})
	}
	wg.Wait()
}

func TestNullAndOptionalFieldsRemainStrict(t *testing.T) {
	type optional struct {
		Value *int     `koanf:"value"`
		Child *service `koanf:"child"`
	}
	equal(t, load(t, testOptions[optional]{}), optional{})
	equal(t, load(t, testOptions[optional]{Defaults: map[string]any{"child": map[string]any{}}}).Child, &service{})
	for _, extension := range []string{"json", "yaml"} {
		for _, input := range []string{`{"value":null}`, `{"child":null}`, `{"child":{"port":null}}`} {
			failure(t, testOptions[optional]{Defaults: map[string]any{"value": 7}, Files: []koanf.File{{Path: file(t, "null."+extension, input)}}}, config.ErrParse)
		}
	}
}

func FuzzLoadYAML(f *testing.F) {
	for _, seed := range []string{"{}", "name: a\nserver: {port: 42}", "tags: [one, two]", "plugins: {nested: [{value: 1}]}", "name: null", "a: &a [*a]", "{}\n---\n{}", "plugins: {a: .nan}"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, content string) {
		if len(content) > 4096 {
			return
		}
		p, err := koanf.New(koanf.Options{Files: []koanf.File{{Path: file(t, "fuzz.yaml", content)}}})
		if err != nil {
			t.Fatal(err)
		}
		active := settings{Name: "active"}
		err = p.Load(&active)
		if err != nil {
			equal(t, active, settings{Name: "active"})
			return
		}
		a := active
		if err := p.Load(&active); err != nil || !reflect.DeepEqual(a, active) {
			t.Fatalf("nondeterministic load: %v", err)
		}
	})
}

func BenchmarkLoad(b *testing.B) {
	for _, useEnv := range []bool{false, true} {
		b.Run(fmt.Sprintf("Env=%v", useEnv), func(b *testing.B) {
			o := koanf.Options{Defaults: defaults()}
			if useEnv {
				o.EnvPrefix = "APP_"
				o.LookupEnv = func(name string) (string, bool) { return "8080", name == "APP_SERVER__PORT" }
			}
			p, err := koanf.New(o)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				var v settings
				if err := p.Load(&v); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
