// Package gocron implements and registers the "gocron" Scheduler provider using
// github.com/go-co-op/gocron/v2. Importing it creates no scheduler resources.
package gocron

import (
	"fmt"
	"time"

	"github.com/gomnium/gomnium/registry"
	"github.com/gomnium/gomnium/scheduler"
)

// Name is this provider's canonical registration name.
const Name = "gocron"

// Options configures one independent scheduler. Hooks are retained and must be
// concurrency safe; time.Location is immutable after construction.
type Options struct {
	// Location selects a canonical loadable timezone by name; nil defaults to UTC.
	// Its public current offset/transition bounds must agree with that named zone,
	// rejecting fixed zones that impersonate zones with different rules.
	Location *time.Location
	// MaxConcurrent is a scheduler-wide limit. Zero is unlimited; negative is
	// invalid. Occurrences exceeding the limit are skipped, never queued.
	MaxConcurrent int
	// ErrorHandler observes non-nil task results and recovered panics inline. Nil
	// uses slog.Default with job ID/category only: Error for failures and Debug
	// for cancellation, omitting task error text and panic values.
	// Handler panics are contained and logged without the panic value.
	ErrorHandler func(scheduler.Failure)
	// ErrorMessage prepares application errors before retaining LastError. Nil uses
	// err.Error, with a safe fallback for empty messages. Explicit empty output
	// suppresses the message. Output is capped at scheduler.MaxErrorMessageBytes,
	// stored as owned UTF-8; formatter panics use a safe fixed fallback. It receives
	// ErrPanic for recovered task panics, never their payload. Like ErrorHandler,
	// it executes outside locks, may run concurrently and must return promptly.
	// Configure redaction when error strings may contain secrets. No raw message
	// is automatically logged; the original error still goes to ErrorHandler.
	ErrorMessage func(error) string
}

func init() { scheduler.MustRegister(Name, New, decodeOptions) }

func decodeOptions(data map[string]any) (Options, error) {
	var o Options
	for key, value := range data {
		switch key {
		case "location":
			name, ok := value.(string)
			if !ok || name == "" || name == "Local" {
				return Options{}, fmt.Errorf("%w: location must be UTC or an IANA timezone", registry.ErrInvalidOptions)
			}
			location, err := time.LoadLocation(name)
			if err != nil {
				return Options{}, fmt.Errorf("%w: unknown location", registry.ErrInvalidOptions)
			}
			o.Location = location
		case "max_concurrent":
			limit, ok := value.(int)
			if !ok {
				return Options{}, fmt.Errorf("%w: max_concurrent must be int", registry.ErrInvalidOptions)
			}
			o.MaxConcurrent = limit
		default:
			return Options{}, fmt.Errorf("%w: unknown option", registry.ErrInvalidOptions)
		}
	}
	return o, nil
}
