// Package loggertest provides reusable, format-neutral Logger provider tests.
package loggertest

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/gomnium/gomnium/logger"
)

// Entry is a decoded record. Flatten group paths with dots, stringify primitive
// values, and expose native level/msg/source fields. source is file:line; native
// text output need not include the function. Keep duplicates in the output
// decoder as test failures rather than silently collapsing them.
type Entry map[string]string

// Factory creates a fresh logger with the given shared dynamic minimum and
// source option, plus a decoded snapshot of its output. Snapshot is called only
// after writes finish. Configure default sensitive keys and error redaction.
// The implementation owns isolated outputs and registers cleanup if necessary.
// Exercise registration, invalid typed options, writer errors and provider-specific
// encoding in the provider's own tests; this suite assumes no particular format.
type Factory func(t *testing.T, level *slog.LevelVar, source bool) (*slog.Logger, func() []Entry)

// Run exercises native slog semantics, independent configuration, concurrency,
// source attribution and the recommended redaction policy for each provider.
func Run(t *testing.T, factory Factory) {
	t.Helper()
	fresh := func(t *testing.T, source bool) (*slog.Logger, *slog.LevelVar, func() []Entry) {
		t.Helper()
		level := new(slog.LevelVar)
		log, snapshot := factory(t, level, source)
		if log == nil || snapshot == nil {
			t.Fatal("factory returned nil")
		}
		return log, level, snapshot
	}
	t.Run("LevelsAndDynamicInheritance", func(t *testing.T) {
		log, level, snapshot := fresh(t, false)
		child := log.With("component", "worker")
		log.Debug("hidden")
		log.Log(context.Background(), logger.LevelTrace, "hidden trace")
		for _, lv := range []slog.Level{slog.LevelInfo, slog.LevelWarn, slog.LevelError} {
			log.Log(context.Background(), lv, lv.String())
		}
		level.Set(slog.LevelDebug)
		child.Debug("debug")
		child.Log(context.Background(), logger.LevelTrace, "still hidden")
		level.Set(logger.LevelTrace)
		child.Log(context.Background(), logger.LevelTrace, "trace")
		entries := snapshot()
		equal(t, len(entries), 5)
		for i, lv := range []string{"INFO", "WARN", "ERROR", "DEBUG", "TRACE"} {
			equal(t, entries[i]["level"], lv)
		}
		equal(t, entries[4]["component"], "worker")
	})
	t.Run("FieldsGroupsAndContext", func(t *testing.T) {
		log, _, snapshot := fresh(t, false)
		child := log.With("request_id", "abc").WithGroup("job").With("component", "scheduler")
		ctx := context.WithValue(context.Background(), contextKey{}, "must not serialize")
		child.InfoContext(ctx, "started", slog.Int("count", 7), slog.Group("details", slog.Bool("ok", true)))
		log.Info("parent")
		child.ErrorContext(ctx, "failed", "code", 42)
		child.WarnContext(ctx, "warning")
		entries := snapshot()
		equal(t, len(entries), 4)
		equal(t, entries[0]["request_id"], "abc")
		equal(t, entries[0]["job.component"], "scheduler")
		equal(t, entries[0]["job.count"], "7")
		equal(t, entries[0]["job.details.ok"], "true")
		equal(t, len(entries[1]), 3) // time, level, msg; no child attributes or source.
		equal(t, entries[2]["job.code"], "42")
		equal(t, entries[3]["level"], "WARN")
	})
	t.Run("IndependentInstances", func(t *testing.T) {
		a, level, outA := fresh(t, false)
		b, _, outB := fresh(t, false)
		if a == b {
			t.Fatal("shared logger")
		}
		level.Set(slog.LevelError)
		a.Info("hidden")
		b.Info("independent")
		equal(t, len(outA()), 0)
		equal(t, len(outB()), 1)
	})
	t.Run("Redaction", func(t *testing.T) {
		log, _, snapshot := fresh(t, false)
		log.With("TOKEN", "secret value").Info("safe",
			slog.Group("profile", "password", "secret value", "name", "alice"),
			slog.Group("authorization", "bearer", "secret value"), slog.Any("error", errors.New("secret value")))
		log.WithGroup("client_secret").With("inherited", "secret value").Info("safe", "value", "secret value")
		entries := snapshot()
		equal(t, entries[0]["TOKEN"], "[REDACTED]")
		equal(t, entries[0]["profile.password"], "[REDACTED]")
		equal(t, entries[0]["profile.name"], "alice")
		equal(t, entries[0]["authorization.bearer"], "[REDACTED]")
		equal(t, entries[0]["error"], "[REDACTED]")
		equal(t, entries[1]["client_secret.inherited"], "[REDACTED]")
		equal(t, entries[1]["client_secret.value"], "[REDACTED]")
	})
	t.Run("Caller", func(t *testing.T) {
		log, _, snapshot := fresh(t, true)
		_, file, line, _ := runtime.Caller(0)
		log.Info("direct")
		child := log.With("component", "child").WithGroup("scope")
		_, _, derivedLine, _ := runtime.Caller(0)
		child.Info("derived")
		entries := snapshot()
		equal(t, entries[0]["source"], filepath.ToSlash(file)+":"+strconv.Itoa(line+1))
		equal(t, entries[1]["source"], filepath.ToSlash(file)+":"+strconv.Itoa(derivedLine+1))
	})
	t.Run("DisabledEvaluation", func(t *testing.T) {
		log, _, snapshot := fresh(t, false)
		calls := new(atomic.Int32)
		log.Debug("hidden", slog.Any("lazy", lazyValue{calls}))
		equal(t, calls.Load(), int32(0))
		log.Info("shown", slog.Any("lazy", lazyValue{calls}))
		// Fan-out may resolve a LogValuer independently at each destination.
		// Only disabled calls promise no evaluation; enabled calls must resolve.
		if calls.Load() < 1 {
			t.Fatal("enabled attribute was not resolved")
		}
		equal(t, snapshot()[0]["lazy"], "resolved")
	})
	t.Run("ConcurrentWritesAndLevelChanges", func(t *testing.T) {
		log, level, snapshot := fresh(t, false)
		var wg sync.WaitGroup
		for i := 0; i < 8; i++ {
			wg.Go(func() {
				child := log.With("component", "worker").WithGroup("job")
				for j := 0; j < 40; j++ {
					level.Set(slog.LevelDebug)
					child.InfoContext(context.Background(), "event", "index", j)
					level.Set(slog.LevelInfo)
				}
			})
		}
		wg.Wait()
		entries := snapshot()
		equal(t, len(entries), 320)
		for _, e := range entries {
			equal(t, e["component"], "worker")
			equal(t, e["msg"], "event")
		}
	})
	t.Run("Timer", func(t *testing.T) {
		log, _, snapshot := fresh(t, false)
		timer := logger.StartTimer()
		before := timer.Elapsed()
		after := timer.Elapsed()
		if before < 0 || after < before {
			t.Fatal("elapsed time went backwards")
		}
		log.Info("timed", slog.Duration("duration", after))
		if strings.TrimSpace(snapshot()[0]["duration"]) == "" {
			t.Fatal("missing duration")
		}
	})
}

type contextKey struct{}
type lazyValue struct{ calls *atomic.Int32 }

func (v lazyValue) LogValue() slog.Value { v.calls.Add(1); return slog.StringValue("resolved") }
func equal[T comparable](t *testing.T, got, want T) {
	t.Helper()
	if got != want {
		t.Fatalf("got %v, want %v", got, want)
	}
}
