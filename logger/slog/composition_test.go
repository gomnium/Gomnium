package slog_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/slogtest"
	"time"

	"github.com/gomnium/gomnium/logger/loggertest"
	provider "github.com/gomnium/gomnium/logger/slog"
)

// The complete provider contract also applies to composed loggers. Each native
// destination owns its formatting/redaction; shared levels here are deliberate.
func TestMultiHandlerContract(t *testing.T) {
	loggertest.Run(t, func(t *testing.T, level *slog.LevelVar, source bool) (*slog.Logger, func() []loggertest.Entry) {
		var first, second bytes.Buffer
		options := provider.Options{Format: provider.JSON, LevelVar: level, AddSource: source, Output: &first}
		a := newDestination(t, options)
		options.Output = &second
		b := newDestination(t, options)
		return slog.New(slog.NewMultiHandler(a.Handler(), b.Handler())), func() []loggertest.Entry {
			entries := decode(t, provider.JSON, first.String())
			// Concurrent writes may interleave differently at each destination.
			if mirror := decode(t, provider.JSON, second.String()); !reflect.DeepEqual(entrySet(t, entries), entrySet(t, mirror)) {
				t.Fatal("destinations received different record sets")
			}
			return entries
		}
	})
}

func TestMultiHandlerIndependentLevelsSourceAndChildren(t *testing.T) {
	var console, structured bytes.Buffer
	consoleLevel, structuredLevel := new(slog.LevelVar), new(slog.LevelVar)
	structuredLevel.Set(slog.LevelError)
	common := provider.Options{AddSource: true}
	consoleOptions := common
	consoleOptions.Output = &console
	consoleOptions.LevelVar = consoleLevel
	structuredOptions := common
	structuredOptions.Output = &structured
	structuredOptions.Format = provider.JSON
	structuredOptions.LevelVar = structuredLevel
	a, b := newDestination(t, consoleOptions), newDestination(t, structuredOptions)
	handlers := []slog.Handler{a.Handler(), b.Handler()}
	log := slog.New(slog.NewMultiHandler(handlers...))
	handlers[0] = nil // composition snapshots its input slice
	worker := log.With("component", "worker").WithGroup("job").With("name", "cleanup")
	worker.Debug("disabled everywhere")
	worker.InfoContext(context.Background(), "started", "count", 7)
	_, file, line, _ := runtime.Caller(0)
	worker.Error("failed", "error_code", "unavailable")
	consoleLevel.Set(slog.LevelError)
	structuredLevel.Set(slog.LevelDebug)
	worker.Debug("structured only")
	log.Info("parent")
	text, objects := decode(t, provider.Text, console.String()), decode(t, provider.JSON, structured.String())
	if len(text) != 2 || len(objects) != 3 {
		t.Fatal(text, objects)
	}
	for _, failure := range []loggertest.Entry{text[1], objects[0]} {
		if failure["msg"] != "failed" || failure["component"] != "worker" || failure["job.name"] != "cleanup" || failure["job.error_code"] != "unavailable" {
			t.Fatal(failure)
		}
		if failure["source"] != filepath.ToSlash(file)+":"+strconv.Itoa(line+1) {
			t.Fatal(failure["source"])
		}
	}
	if objects[1]["msg"] != "structured only" || objects[2]["job.name"] != "" {
		t.Fatal(objects)
	}
	var raw []map[string]any
	decoder := json.NewDecoder(strings.NewReader(structured.String()))
	for decoder.More() {
		var entry map[string]any
		if err := decoder.Decode(&entry); err != nil {
			t.Fatal(err)
		}
		raw = append(raw, entry)
	}
	if !strings.HasSuffix(raw[0]["source"].(map[string]any)["function"].(string), ".TestMultiHandlerIndependentLevelsSourceAndChildren") {
		t.Fatal(raw[0])
	}
}

func TestMultiHandlerSharedPrivacyPolicy(t *testing.T) {
	for _, keys := range [][]string{nil, {}, {"custom_private", "password", "token", "authorization", "secret", "api_key", "client_secret"}} {
		t.Run(policyName(keys), func(t *testing.T) {
			var text, jsonOutput bytes.Buffer
			policy := provider.Options{RedactKeys: keys} // same policy for every branch
			aOptions := policy
			aOptions.Output = &text
			bOptions := policy
			bOptions.Output = &jsonOutput
			bOptions.Format = provider.JSON
			a, b := newDestination(t, aOptions), newDestination(t, bOptions)
			log := slog.New(slog.NewMultiHandler(a.Handler(), b.Handler()))
			calls := new(atomic.Int32)
			log.With("Token", "private-token").WithGroup("request").With("password", "private-password").Error("operation failed",
				slog.Group("Authorization", "bearer", "private-bearer"),
				slog.Group("profile", "api_key", "private-api-key", "name", "alice"),
				slog.Group("secret", "value", "private-secret"),
				slog.Any("cause", errorValue{calls}),
				slog.Group("error", "code", "upstream_unavailable", "retryable", true))
			log.WithGroup("client_secret").With("inherited", "private-client").Info("safe", "current", "private-current")
			if len(keys) > 0 {
				log.Info("custom", "custom_private", "private-custom")
			}
			if calls.Load() != 0 {
				t.Fatal("redacted error was formatted")
			}
			for _, destination := range []struct {
				format provider.Format
				output string
			}{{provider.Text, text.String()}, {provider.JSON, jsonOutput.String()}} {
				entries := decode(t, destination.format, destination.output)
				e := entries[0]
				if e["request.cause"] != "[REDACTED]" || e["request.error.code"] != "upstream_unavailable" || e["request.error.retryable"] != "true" || e["request.profile.name"] != "alice" {
					t.Fatal(e)
				}
				if len(keys) == 0 && keys != nil {
					if e["Token"] != "private-token" || e["request.password"] != "private-password" {
						t.Fatal("explicit empty key policy lost", e)
					}
				} else {
					if strings.Contains(destination.output, "private-") {
						t.Fatal("privacy failure", destination.output)
					}
					for _, key := range []string{"Token", "request.password", "request.Authorization.bearer", "request.profile.api_key", "request.secret.value"} {
						if e[key] != "[REDACTED]" {
							t.Fatal(key, e)
						}
					}
					if len(keys) > 0 && entries[2]["custom_private"] != "[REDACTED]" {
						t.Fatal(entries[2])
					}
					if entries[1]["client_secret.inherited"] != "[REDACTED]" || entries[1]["client_secret.current"] != "[REDACTED]" {
						t.Fatal(entries[1])
					}
				}
			}
		})
	}
}

func policyName(keys []string) string {
	if keys == nil {
		return "defaults"
	}
	if len(keys) == 0 {
		return "explicit-empty"
	}
	return "custom"
}

func TestMultiHandlerFailuresContinueAndRemainObservable(t *testing.T) {
	var healthy bytes.Buffer
	first, last := new(failedWriter), new(otherFailedWriter)
	a := newDestination(t, provider.Options{Output: first})
	b := newDestination(t, provider.Options{Output: &healthy, Format: provider.JSON})
	c := newDestination(t, provider.Options{Output: last, Level: slog.LevelError})
	log := slog.New(slog.NewMultiHandler(a.Handler(), b.Handler(), c.Handler())).With("component", "worker").WithGroup("job")
	// A return error does not stop later destinations; Logger itself discards it.
	log.Info("info", "name", "cleanup")
	if first.calls.Load() != 1 || last.calls != 0 {
		t.Fatal("per-destination filtering")
	}
	if got := decode(t, provider.JSON, healthy.String()); len(got) != 1 || got[0]["job.name"] != "cleanup" {
		t.Fatal(got)
	}
	record := slog.NewRecord(time.Now(), slog.LevelError, "explicit", 0)
	record.AddAttrs(slog.String("name", "cleanup"))
	err := log.Handler().Handle(context.Background(), record)
	if !errors.Is(err, io.ErrClosedPipe) || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
	if len(decode(t, provider.JSON, healthy.String())) != 2 {
		t.Fatal("healthy destination skipped")
	}
	if first.calls.Load() != 2 || last.calls != 1 {
		t.Fatal("missing destination attempt")
	}
}

type otherFailedWriter struct{ calls int }

func (w *otherFailedWriter) Write([]byte) (int, error) { w.calls++; return 0, io.ErrUnexpectedEOF }

// A fault-injection handler owns a cloned record before transforming it. The
// sibling must receive the original, including attributes beyond inline storage.
type transformingFailure struct{ slog.Handler }

func (h transformingFailure) Handle(ctx context.Context, r slog.Record) error {
	r = r.Clone()
	r.Message = "changed"
	r.Level = slog.LevelWarn
	r.Time = time.Time{}
	r.PC = 0
	for i := 0; i < 12; i++ {
		r.AddAttrs(slog.Int("added", i))
	}
	if err := h.Handler.Handle(ctx, r); err != nil {
		return err
	}
	return io.ErrUnexpectedEOF
}
func (h transformingFailure) WithAttrs(a []slog.Attr) slog.Handler {
	return transformingFailure{h.Handler.WithAttrs(a)}
}
func (h transformingFailure) WithGroup(name string) slog.Handler {
	return transformingFailure{h.Handler.WithGroup(name)}
}

func TestMultiHandlerRecordIsolation(t *testing.T) {
	var healthy, changed bytes.Buffer
	a := newDestination(t, provider.Options{Output: &changed, Format: provider.JSON})
	b := newDestination(t, provider.Options{Output: &healthy, Format: provider.JSON})
	log := slog.New(slog.NewMultiHandler(transformingFailure{a.Handler()}, b.Handler())).With("component", "worker").WithGroup("job")
	attrs := []slog.Attr{}
	for i := 0; i < 10; i++ {
		attrs = append(attrs, slog.Int("field"+strconv.Itoa(i), i))
	}
	log.LogAttrs(context.Background(), slog.LevelInfo, "original", attrs...)
	entries := decode(t, provider.JSON, healthy.String())
	if len(entries) != 1 || entries[0]["msg"] != "original" || entries[0]["level"] != "INFO" || entries[0]["job.added"] != "" || entries[0]["job.field9"] != "9" {
		t.Fatal(entries)
	}
	// Use ordinary decoding for the deliberately repeated fault-injection key.
	var fault map[string]any
	if err := json.Unmarshal(changed.Bytes(), &fault); err != nil {
		t.Fatal(err)
	}
	if fault["msg"] != "changed" || fault["level"] != "WARN" {
		t.Fatal(fault)
	}
}

func TestMultiHandlerConcurrentMixedLevels(t *testing.T) {
	var text, jsonOutput bytes.Buffer
	a := newDestination(t, provider.Options{Output: &text})
	b := newDestination(t, provider.Options{Output: &jsonOutput, Format: provider.JSON, Level: slog.LevelError})
	log := slog.New(slog.NewMultiHandler(a.Handler(), b.Handler()))
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Go(func() {
			child := log.With("component", "worker").WithGroup("job")
			for j := 0; j < 30; j++ {
				child.Info("progress", "index", j)
				child.Error("failure", "error_code", "unavailable")
			}
		})
	}
	wg.Wait()
	if len(decode(t, provider.Text, text.String())) != 480 || len(decode(t, provider.JSON, jsonOutput.String())) != 240 {
		t.Fatal("lost records")
	}
}

func TestStandardSlogContract(t *testing.T) {
	// Exercise the configured handler and its native multi-handler composition;
	// slogtest checks the native contract, while loggertest checks Gomnium policy.
	for _, count := range []int{1, 2} {
		t.Run(strconv.Itoa(count), func(t *testing.T) {
			outputs := make([]bytes.Buffer, count)
			handlers := make([]slog.Handler, count)
			for i := range handlers {
				handlers[i] = newDestination(t, provider.Options{Format: provider.JSON, Output: &outputs[i]}).Handler()
			}
			h := handlers[0]
			if count > 1 {
				h = slog.NewMultiHandler(handlers...)
			}
			var captured [][]map[string]any
			err := slogtest.TestHandler(h, func() []map[string]any {
				for i := range outputs {
					var records []map[string]any
					decoder := json.NewDecoder(&outputs[i])
					for decoder.More() {
						var e map[string]any
						if err := decoder.Decode(&e); err != nil {
							t.Fatal(err)
						}
						records = append(records, e)
					}
					captured = append(captured, records)
				}
				return captured[0]
			})
			if err != nil {
				t.Fatal(err)
			}
			for _, records := range captured[1:] {
				if !reflect.DeepEqual(captured[0], records) {
					t.Fatal("slogtest destinations diverged")
				}
			}
		})
	}
}

func newDestination(t *testing.T, o provider.Options) *slog.Logger {
	t.Helper()
	log, err := provider.New(o)
	if err != nil {
		t.Fatal(err)
	}
	return log
}

func BenchmarkMultiHandler(b *testing.B) {
	a, err := provider.New(provider.Options{Output: io.Discard})
	if err != nil {
		b.Fatal(err)
	}
	c, err := provider.New(provider.Options{Output: io.Discard, Format: provider.JSON, Level: slog.LevelError})
	if err != nil {
		b.Fatal(err)
	}
	log := slog.New(slog.NewMultiHandler(a.Handler(), c.Handler())).With("component", "worker")
	for _, tc := range []struct {
		name  string
		level slog.Level
	}{{"DisabledDebug", slog.LevelDebug}, {"InfoOneDestination", slog.LevelInfo}, {"ErrorTwoDestinations", slog.LevelError}} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				log.LogAttrs(context.Background(), tc.level, "event", slog.Int("count", 7))
			}
		})
	}
}

func entrySet(t *testing.T, entries []loggertest.Entry) []string {
	t.Helper()
	set := make([]string, len(entries))
	for i, entry := range entries {
		encoded, err := json.Marshal(entry)
		if err != nil {
			t.Fatal(err)
		}
		set[i] = string(encoded)
	}
	slices.Sort(set)
	return set
}
