package slog_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gomnium/gomnium/logger"
	"github.com/gomnium/gomnium/logger/loggertest"
	provider "github.com/gomnium/gomnium/logger/slog"
	"github.com/gomnium/gomnium/registry"
)

func TestContract(t *testing.T) {
	for _, format := range []provider.Format{provider.JSON, provider.Text} {
		t.Run(string(format), func(t *testing.T) {
			loggertest.Run(t, func(t *testing.T, level *slog.LevelVar, source bool) (*slog.Logger, func() []loggertest.Entry) {
				t.Helper()
				var output bytes.Buffer
				log, err := logger.New("SLOG", provider.Options{Output: &output, Format: format, LevelVar: level, AddSource: source})
				if err != nil {
					t.Fatal(err)
				}
				return log, func() []loggertest.Entry { return decode(t, format, output.String()) }
			})
		})
	}
}

var textFields = regexp.MustCompile(`([^= ]+)=("(?:[^"\\]|\\.)*"|[^ ]*)`)

func decode(t *testing.T, format provider.Format, output string) []loggertest.Entry {
	t.Helper()
	entries := []loggertest.Entry{}
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		if line == "" {
			continue
		}
		entry := loggertest.Entry{}
		if format == provider.JSON {
			var object map[string]any
			d := json.NewDecoder(strings.NewReader(line))
			d.UseNumber()
			object = readJSON(t, d).(map[string]any)
			var flatten func(string, map[string]any)
			flatten = func(prefix string, m map[string]any) {
				for key, v := range m {
					name := prefix + key
					if name == "source" {
						source := v.(map[string]any)
						entry[name] = source["file"].(string) + ":" + string(source["line"].(json.Number))
						continue
					}
					if group, ok := v.(map[string]any); ok {
						flatten(name+".", group)
					} else {
						entry[name] = fmt.Sprint(v)
					}
				}
			}
			flatten("", object)
		} else {
			for _, match := range textFields.FindAllStringSubmatch(line, -1) {
				value := match[2]
				if strings.HasPrefix(value, `"`) {
					var err error
					value, err = strconv.Unquote(value)
					if err != nil {
						t.Fatal(err)
					}
				}
				if _, duplicate := entry[match[1]]; duplicate {
					t.Fatalf("duplicate attribute: %s", match[1])
				}
				entry[match[1]] = value
			}
		}
		entries = append(entries, entry)
	}
	return entries
}

func TestOptions(t *testing.T) {
	var nilBuffer *bytes.Buffer
	for _, options := range []provider.Options{
		{Format: "XML"}, {Output: nilBuffer}, {Level: slog.LevelDebug, LevelVar: new(slog.LevelVar)}, {RedactKeys: []string{""}},
	} {
		if log, err := provider.New(options); log != nil || !errors.Is(err, registry.ErrInvalidOptions) {
			t.Fatal(log, err)
		}
	}
	for _, options := range []any{nil, map[string]any{}, struct{}{}} {
		if log, err := logger.New(provider.Name, options); log != nil || !errors.Is(err, registry.ErrInvalidOptions) {
			t.Fatal(log, err)
		}
	}
	before := slog.Default()
	log, err := provider.New(provider.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := log.Handler().(*slog.TextHandler); !ok {
		t.Fatal("default format")
	}
	if log.Enabled(context.Background(), slog.LevelDebug) || !log.Enabled(context.Background(), slog.LevelInfo) {
		t.Fatal("default minimum")
	}
	if slog.Default() != before {
		t.Fatal("changed application default")
	}
}

func TestRedactionOptionsAndResolution(t *testing.T) {
	for _, format := range []provider.Format{provider.Text, provider.JSON} {
		t.Run(string(format), func(t *testing.T) {
			var output bytes.Buffer
			keys := []string{"private"}
			log, err := provider.New(provider.Options{Output: &output, Format: format, RedactKeys: keys, DisableErrorRedaction: true})
			if err != nil {
				t.Fatal(err)
			}
			keys[0] = "public" // configuration was snapshotted
			calls := new(atomic.Int32)
			log.With("private", value{calls}).WithGroup("group").Info("safe", slog.Any("resolved", value{calls}), "public", "visible", "password", "explicitly allowed", slog.Any("error", errors.New("allowed error")))
			if calls.Load() != 2 {
				t.Fatal("LogValuer must be resolved before replacement", calls.Load())
			}
			e := decode(t, format, output.String())[0]
			if e["private"] != "[REDACTED]" || e["group.resolved"] != "resolved" || e["group.public"] != "visible" || e["group.password"] != "explicitly allowed" || e["group.error"] != "allowed error" {
				t.Fatal(e)
			}
			output.Reset()
			open, err := provider.New(provider.Options{Output: &output, Format: format, RedactKeys: []string{}, DisableErrorRedaction: true})
			if err != nil {
				t.Fatal(err)
			}
			open.Info("safe", "password", "visible")
			if decode(t, format, output.String())[0]["password"] != "visible" {
				t.Fatal("empty policy")
			}
		})
	}
}

type value struct{ calls *atomic.Int32 }

func (v value) LogValue() slog.Value { v.calls.Add(1); return slog.StringValue("resolved") }

type errorValue struct{ calls *atomic.Int32 }

func (e errorValue) Error() string { e.calls.Add(1); return "do not format" }

func TestErrorRedactionAvoidsFormatting(t *testing.T) {
	for _, format := range []provider.Format{provider.Text, provider.JSON} {
		var output bytes.Buffer
		log, err := provider.New(provider.Options{Output: &output, Format: format})
		if err != nil {
			t.Fatal(err)
		}
		calls := new(atomic.Int32)
		log.Info("safe", slog.Any("failure", errorValue{calls}))
		if calls.Load() != 0 || !strings.Contains(output.String(), "[REDACTED]") {
			t.Fatal(output.String(), calls.Load())
		}
	}
}

func TestLevelsAndAttributes(t *testing.T) {
	var output bytes.Buffer
	log, err := provider.New(provider.Options{Output: &output, Format: provider.JSON, Level: logger.LevelTrace})
	if err != nil {
		t.Fatal(err)
	}
	log.LogAttrs(context.Background(), logger.LevelTrace, "trace", slog.Int("count", 3), slog.Group("nested", slog.Any("level", logger.LevelTrace)), slog.Any("payload", map[string]string{"password": "not inspected"}))
	e := decode(t, provider.JSON, output.String())[0]
	if e["level"] != "TRACE" || e["nested.level"] != "DEBUG-4" || e["count"] != "3" || e["payload.password"] != "not inspected" {
		t.Fatal(e)
	}
	output.Reset()
	log.Log(context.Background(), slog.Level(2), "custom")
	if decode(t, provider.JSON, output.String())[0]["level"] != "INFO+2" {
		t.Fatal(output.String())
	}
}

func TestSourceFunctionAndDerivedLocation(t *testing.T) {
	var output bytes.Buffer
	log, err := provider.New(provider.Options{Output: &output, Format: provider.JSON, AddSource: true})
	if err != nil {
		t.Fatal(err)
	}
	child := log.With("component", "child")
	_, file, line, _ := runtime.Caller(0)
	child.Info("source")
	var e struct{ Source slog.Source }
	if err := json.Unmarshal(output.Bytes(), &e); err != nil {
		t.Fatal(err)
	}
	if e.Source.File != file || e.Source.Line != line+1 || !strings.HasSuffix(e.Source.Function, ".TestSourceFunctionAndDerivedLocation") {
		t.Fatal(e.Source)
	}
	if filepath.Base(e.Source.File) != "slog_test.go" {
		t.Fatal(e.Source)
	}
}

type failedWriter struct{ calls atomic.Int32 }

func (w *failedWriter) Write([]byte) (int, error) { w.calls.Add(1); return 0, io.ErrClosedPipe }
func TestWriterErrorsAndOwnership(t *testing.T) {
	w := new(failedWriter)
	log, err := provider.New(provider.Options{Output: w})
	if err != nil {
		t.Fatal(err)
	}
	log.Info("standard slog discards handler errors")
	if w.calls.Load() != 1 {
		t.Fatal("writer not called")
	}
	if err := log.Handler().Handle(context.Background(), slog.NewRecord(time.Now(), slog.LevelInfo, "explicit", 0)); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal(err)
	}
	owned := new(ownedWriter)
	log, err = provider.New(provider.Options{Output: owned})
	if err != nil {
		t.Fatal(err)
	}
	log.Info("owned")
	if owned.closed {
		t.Fatal("closed application writer")
	}
}

type ownedWriter struct {
	bytes.Buffer
	closed bool
}

func (w *ownedWriter) Close() error { w.closed = true; return nil }

func BenchmarkLogging(b *testing.B) {
	for _, format := range []provider.Format{provider.Text, provider.JSON} {
		b.Run(string(format), func(b *testing.B) {
			log, err := provider.New(provider.Options{Output: io.Discard, Format: format})
			if err != nil {
				b.Fatal(err)
			}
			child := log.With("component", "worker", "instance", 42)
			for _, tc := range []struct {
				name string
				run  func()
			}{
				{"DisabledDebug", func() { log.Debug("disabled") }},
				{"Info", func() { log.Info("event") }},
				{"Structured", func() {
					log.LogAttrs(context.Background(), slog.LevelInfo, "event", slog.String("component", "worker"), slog.Int("count", 42))
				}},
				{"Child", func() { child.Info("event") }},
			} {
				b.Run(tc.name, func(b *testing.B) {
					b.ReportAllocs()
					for b.Loop() {
						tc.run()
					}
				})
			}
		})
	}
}

func TestAllDefaultSensitiveKeysAndResolvedGroups(t *testing.T) {
	for _, format := range []provider.Format{provider.Text, provider.JSON} {
		t.Run(string(format), func(t *testing.T) {
			var output bytes.Buffer
			log, err := provider.New(provider.Options{Format: format, Output: &output})
			if err != nil {
				t.Fatal(err)
			}
			attrs := []slog.Attr{}
			for _, key := range []string{"PASSWORD", "Token", "authorization", "secret", "api_key", "client_secret"} {
				attrs = append(attrs, slog.String(key, "sensitive"))
			}
			attrs = append(attrs, slog.Any("resolved", groupValue{}))
			log.WithGroup("outer").LogAttrs(context.Background(), slog.LevelInfo, "safe", attrs...)
			e := decode(t, format, output.String())[0]
			for _, key := range []string{"PASSWORD", "Token", "authorization", "secret", "api_key", "client_secret", "resolved.password"} {
				if e["outer."+key] != "[REDACTED]" {
					t.Fatal(key, e)
				}
			}
			if e["outer.resolved.public"] != "visible" || strings.Contains(output.String(), "sensitive") {
				t.Fatal(output.String())
			}
		})
	}
}

type groupValue struct{}

func (groupValue) LogValue() slog.Value {
	return slog.GroupValue(slog.String("password", "sensitive"), slog.String("public", "visible"))
}

func TestConcurrentConstruction(t *testing.T) {
	options := provider.Options{Output: io.Discard, RedactKeys: []string{"password"}}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Go(func() {
			for j := 0; j < 20; j++ {
				log, err := provider.New(options)
				if err != nil {
					t.Error(err)
					return
				}
				log.With("component", "worker").Info("safe", "password", "sensitive")
			}
		})
	}
	wg.Wait()
}

func readJSON(t *testing.T, d *json.Decoder) any {
	t.Helper()
	token, err := d.Token()
	if err != nil {
		t.Fatal(err)
	}
	switch token {
	case json.Delim('{'):
		object := make(map[string]any)
		for d.More() {
			key, err := d.Token()
			if err != nil {
				t.Fatal(err)
			}
			name := key.(string)
			if _, ok := object[name]; ok {
				t.Fatalf("duplicate JSON attribute: %s", name)
			}
			object[name] = readJSON(t, d)
		}
		if _, err := d.Token(); err != nil {
			t.Fatal(err)
		}
		return object
	case json.Delim('['):
		var array []any
		for d.More() {
			array = append(array, readJSON(t, d))
		}
		if _, err := d.Token(); err != nil {
			t.Fatal(err)
		}
		return array
	default:
		return token
	}
}
