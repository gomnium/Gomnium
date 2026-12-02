// Package logger constructs independent standard slog loggers through registered
// provider factories. It neither creates nor changes an application default.
package logger

import (
	"errors"
	"log/slog"
	"reflect"

	"github.com/gomnium/gomnium/registry"
)

// LevelTrace is below Debug. Use Logger.Log or LogAttrs to emit trace records.
// Providers should render this level as TRACE; other custom levels follow slog.
const LevelTrace slog.Level = -8

// ErrInvalidProvider reports a factory returning a nil logger, nil handler,
// or typed-nil handler.
var ErrInvalidProvider = errors.New("logger: nil logger or handler")

var providers registry.Registry[*slog.Logger]

// Register stores a typed factory and optional map decoder without constructing
// a logger. Names, duplicate handling and errors follow Registry's contract.
// Each factory must return an independent, usable logger with a concurrency-safe
// slog.Handler. Factories and decoders must support concurrent calls. Providers
// document level controls, redaction, output formats and resource ownership.
func Register[O any](name string, factory func(O) (*slog.Logger, error), decode func(map[string]any) (O, error)) error {
	return registry.Register(&providers, name, factory, decode)
}

// MustRegister is Register for initialization; it panics on registration errors.
func MustRegister[O any](name string, factory func(O) (*slog.Logger, error), decode func(map[string]any) (O, error)) {
	registry.MustRegister(&providers, name, factory, decode)
}

// Providers returns a sorted snapshot of canonical provider names.
func Providers() []string { return providers.Names() }

// New constructs an independent *slog.Logger using a registered provider.
// Import the provider package first. Untyped nil options are rejected. Errors
// retain their identity through errors.Is. Resources remain application-owned.
// No implicit logger, shared configuration, goroutines or global default is added.
func New(name string, options any) (*slog.Logger, error) {
	log, err := providers.Create(name, options)
	if err != nil {
		return nil, err
	}
	if log == nil || log.Handler() == nil {
		return nil, ErrInvalidProvider
	}
	// An interface containing a nil pointer (or another nil-capable handler
	// value) is not itself nil. Validate once here, never on the logging path.
	v := reflect.ValueOf(log.Handler())
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		if v.IsNil() {
			return nil, ErrInvalidProvider
		}
	}
	return log, nil
}
