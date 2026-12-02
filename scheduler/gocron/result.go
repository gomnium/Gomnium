package gocron

import (
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/gomnium/gomnium/scheduler"
)

// cancellation requires the actual execution context's cancellation. A joined
// error that also reports an application failure remains a failure, even when
// wrapped. The original error is always preserved for the observer.
func cancellation(err, cause error) bool {
	if cause == nil || err == nil {
		return false
	}
	switch e := err.(type) {
	case interface{ Unwrap() []error }:
		children := e.Unwrap()
		if len(children) == 0 {
			return false
		}
		for _, child := range children {
			if !cancellation(child, cause) {
				return false
			}
		}
		return true
	case interface{ Unwrap() error }:
		return cancellation(e.Unwrap(), cause)
	default:
		return errors.Is(err, cause)
	}
}

func (p *provider) message(err error) (message string) {
	// Both Error and the configured formatter are application code. A broken
	// formatter must not lose the task failure or crash the scheduler. Never fall
	// back to raw error text after a redactor fails.
	message = "job error message unavailable"
	defer func() { _ = recover() }()
	if p.errorMessage != nil {
		message = p.errorMessage(err) // Empty intentionally suppresses stored diagnostics.
	} else {
		message = err.Error()
		if message == "" {
			message = "job execution failed"
		}
	}
	// Bound work before repairing UTF-8, then cap again if replacements expanded
	// the prefix. Clone so a short message cannot retain a huge backing string.
	if len(message) > scheduler.MaxErrorMessageBytes {
		message = message[:scheduler.MaxErrorMessageBytes]
	}
	message = strings.ToValidUTF8(message, "\uFFFD")
	if len(message) > scheduler.MaxErrorMessageBytes {
		message = message[:scheduler.MaxErrorMessageBytes]
		for !utf8.ValidString(message) {
			message = message[:len(message)-1]
		}
	}
	return strings.Clone(message)
}
