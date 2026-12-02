package logger_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/gomnium/gomnium/logger"
	"github.com/gomnium/gomnium/registry"
)

var sequence atomic.Int64

func unique() string { return fmt.Sprintf("logger-test-%d", sequence.Add(1)) }
func factory(struct{}) (*slog.Logger, error) {
	return slog.New(slog.NewTextHandler(io.Discard, nil)), nil
}

func TestRegistry(t *testing.T) {
	name := unique()
	if err := logger.Register(name, factory, nil); err != nil {
		t.Fatal(err)
	}
	if err := logger.Register(name, factory, nil); !errors.Is(err, registry.ErrDuplicate) {
		t.Fatal(err)
	}
	if err := logger.Register("", factory, nil); !errors.Is(err, registry.ErrInvalidName) {
		t.Fatal(err)
	}
	if err := logger.Register(unique(), (func(struct{}) (*slog.Logger, error))(nil), nil); !errors.Is(err, registry.ErrInvalidFactory) {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		options any
		want    error
	}{
		{"missing", struct{}{}, registry.ErrNotFound}, {"", struct{}{}, registry.ErrInvalidName},
		{name, nil, registry.ErrInvalidOptions}, {name, 1, registry.ErrInvalidOptions},
	} {
		if p, err := logger.New(tc.name, tc.options); p != nil || !errors.Is(err, tc.want) {
			t.Fatalf("%v %v", p, err)
		}
	}
	upper := "UPPER-" + unique()
	logger.MustRegister(upper, factory, nil)
	if err := logger.Register(strings.ToLower(upper), factory, nil); !errors.Is(err, registry.ErrDuplicate) {
		t.Fatal(err)
	}
	if _, err := logger.New(strings.ToLower(upper), struct{}{}); err != nil {
		t.Fatal(err)
	}
	a, err := logger.New(name, struct{}{})
	if err != nil {
		t.Fatal(err)
	}
	b, err := logger.New(name, struct{}{})
	if err != nil || a == b {
		t.Fatal("instances not independent", err)
	}
	names := logger.Providers()
	if !slices.IsSorted(names) {
		t.Fatal(names)
	}
	names[0] = "changed"
	if slices.Contains(logger.Providers(), "changed") {
		t.Fatal("snapshot aliases registry")
	}
	t.Run("MustPanic", func(t *testing.T) {
		defer func() {
			if recover() == nil {
				t.Fatal("expected panic")
			}
		}()
		logger.MustRegister(name, factory, nil)
	})
}

func TestFactoryFailuresAndDecode(t *testing.T) {
	nameWithZero := unique()
	logger.MustRegister(nameWithZero, func(struct{}) (*slog.Logger, error) { return new(slog.Logger), nil }, nil)
	if p, err := logger.New(nameWithZero, struct{}{}); p != nil || !errors.Is(err, logger.ErrInvalidProvider) {
		t.Fatal(p, err)
	}
	for _, failure := range []error{nil, io.ErrUnexpectedEOF} {
		name := unique()
		logger.MustRegister(name, func(struct{}) (*slog.Logger, error) { return nil, failure }, nil)
		want := failure
		if want == nil {
			want = logger.ErrInvalidProvider
		}
		if p, err := logger.New(name, struct{}{}); p != nil || !errors.Is(err, want) {
			t.Fatal(p, err)
		}
	}
	name := unique()
	logger.MustRegister(name, factory, func(m map[string]any) (struct{}, error) {
		if len(m) != 0 {
			return struct{}{}, io.EOF
		}
		return struct{}{}, nil
	})
	if _, err := logger.New(name, map[string]any{}); err != nil {
		t.Fatal(err)
	}
	if _, err := logger.New(name, map[string]any{"invalid": true}); !errors.Is(err, registry.ErrInvalidOptions) || !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
}

func TestConcurrentRegistrationConstruction(t *testing.T) {
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Go(func() {
			name := unique()
			if err := logger.Register(name, factory, nil); err != nil {
				t.Error(err)
				return
			}
			for j := 0; j < 20; j++ {
				if _, err := logger.New(name, struct{}{}); err != nil {
					t.Error(err)
				}
				_ = logger.Providers()
			}
		})
	}
	wg.Wait()
}

// Native handlers receive the original request context; neither Registry nor
// Logger inserts a wrapper that substitutes or serializes it.
func TestCustomHandlerContext(t *testing.T) {
	name := unique()
	var enabledContext, handledContext context.Context
	calls := 0
	logger.MustRegister(name, func(struct{}) (*slog.Logger, error) {
		return slog.New(contextHandler{slog.NewTextHandler(io.Discard, nil), &enabledContext, &handledContext, &calls}), nil
	}, nil)
	log, err := logger.New(name, struct{}{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.WithValue(context.Background(), struct{}{}, "correlation")
	log.With("component", "custom").WithGroup("request").InfoContext(ctx, "event")
	if enabledContext != ctx || handledContext != ctx || calls != 1 {
		t.Fatal("context was not propagated")
	}
	log.DebugContext(ctx, "disabled")
	if calls != 1 {
		t.Fatal("disabled message reached Handle")
	}
}

type contextHandler struct {
	slog.Handler
	enabled, handled *context.Context
	calls            *int
}

func (h contextHandler) Enabled(ctx context.Context, l slog.Level) bool {
	*h.enabled = ctx
	return h.Handler.Enabled(ctx, l)
}
func (h contextHandler) Handle(ctx context.Context, r slog.Record) error {
	*h.handled = ctx
	*h.calls++
	return h.Handler.Handle(ctx, r)
}
func (h contextHandler) WithAttrs(a []slog.Attr) slog.Handler {
	h.Handler = h.Handler.WithAttrs(a)
	return h
}
func (h contextHandler) WithGroup(name string) slog.Handler {
	h.Handler = h.Handler.WithGroup(name)
	return h
}

func TestTypedNilHandlers(t *testing.T) {
	for _, h := range []slog.Handler{(*slog.JSONHandler)(nil), nilHandlerFunc(nil)} {
		name := unique()
		logger.MustRegister(name, func(struct{}) (*slog.Logger, error) { return slog.New(h), nil }, nil)
		log, err := logger.New(name, struct{}{})
		if log != nil || !errors.Is(err, logger.ErrInvalidProvider) {
			t.Fatal(log, err)
		}
	}
	// Invalid-looking partial results must not hide the original factory failure.
	name := unique()
	logger.MustRegister(name, func(struct{}) (*slog.Logger, error) {
		return slog.New((*slog.TextHandler)(nil)), fmt.Errorf("factory: %w", io.ErrClosedPipe)
	}, nil)
	if log, err := logger.New(name, struct{}{}); log != nil || !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal(log, err)
	}
}

type nilHandlerFunc func(context.Context, slog.Record) error

func (h nilHandlerFunc) Enabled(context.Context, slog.Level) bool        { return true }
func (h nilHandlerFunc) Handle(ctx context.Context, r slog.Record) error { return h(ctx, r) }
func (h nilHandlerFunc) WithAttrs([]slog.Attr) slog.Handler              { return h }
func (h nilHandlerFunc) WithGroup(string) slog.Handler                   { return h }
