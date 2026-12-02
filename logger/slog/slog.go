package slog

import (
	"fmt"
	"log/slog"
	"os"
	"reflect"
	"strings"

	"github.com/gomnium/gomnium/logger"
	"github.com/gomnium/gomnium/registry"
)

func init() { logger.MustRegister(Name, New, nil) }

// New constructs an independent native slog logger. The zero options use text,
// Info, stdout, no source and the default redaction policy. Configuration failures
// wrap registry.ErrInvalidOptions without printing option values. Dynamic map
// decoding is deliberately unsupported; use typed Options.
func New(o Options) (*slog.Logger, error) {
	if o.Format == "" {
		o.Format = Text
	}
	if o.Format != Text && o.Format != JSON {
		return nil, invalid("Format")
	}
	if o.LevelVar != nil && o.Level != slog.LevelInfo {
		return nil, invalid("Level and LevelVar conflict")
	}
	if o.Output == nil {
		o.Output = os.Stdout
	} else {
		v := reflect.ValueOf(o.Output)
		switch v.Kind() {
		case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
			if v.IsNil() {
				return nil, invalid("Output")
			}
		}
	}
	keys := o.RedactKeys
	if keys == nil {
		keys = []string{"password", "token", "authorization", "secret", "api_key", "client_secret"}
	}
	sensitive := make(map[string]bool, len(keys))
	for _, key := range keys {
		if key == "" {
			return nil, invalid("RedactKeys")
		}
		sensitive[strings.ToLower(key)] = true
	}
	var level slog.Leveler = o.Level
	if o.LevelVar != nil {
		level = o.LevelVar
	}
	opts := &slog.HandlerOptions{Level: level, AddSource: o.AddSource,
		ReplaceAttr: replacement(sensitive, !o.DisableErrorRedaction)}
	var handler slog.Handler
	if o.Format == JSON {
		handler = slog.NewJSONHandler(o.Output, opts)
	} else {
		handler = slog.NewTextHandler(o.Output, opts)
	}
	return slog.New(handler), nil
}

func invalid(field string) error {
	return fmt.Errorf("%w: logger/slog: %s", registry.ErrInvalidOptions, field)
}
