// Package slog implements and registers the "slog" Logger provider using the
// standard library's JSONHandler and TextHandler. Importing it opens no outputs.
package slog

import (
	"io"
	"log/slog"
)

// Name is the canonical provider registration name.
const Name = "slog"

// Format selects a native slog output format.
type Format string

const (
	Text Format = "text" // Text selects human-readable slog text output.
	JSON Format = "json" // JSON selects one JSON object per line.
)

// Options configures an independent logger. Callers must not mutate RedactKeys
// during construction. New snapshots that slice; writer and LevelVar are retained.
type Options struct {
	// Format defaults to Text. Only Text and JSON are accepted.
	Format Format
	// Level is the fixed minimum severity, default Info. Any slog level is valid.
	// When LevelVar is supplied, Level must be zero (Info); LevelVar takes precedence.
	Level slog.Level
	// LevelVar opts into dynamic levels; its initial value is application-owned.
	// Children inherit it. Share it between instances only deliberately.
	LevelVar *slog.LevelVar
	// Output defaults to os.Stdout. A typed-nil writer is invalid. The application
	// owns flushing/closing; this provider never closes or rotates outputs.
	Output io.Writer
	// AddSource enables native file, function and line reporting.
	AddSource bool
	// RedactKeys are case-insensitive exact attribute keys. Nil uses password,
	// token, authorization, secret, api_key and client_secret. A non-nil empty slice
	// disables key redaction. Empty key entries are invalid. Sensitive group names
	// redact all leaves in that group, including attributes inherited through With.
	RedactKeys []string
	// DisableErrorRedaction allows error-valued attributes to be formatted. By
	// default all error-valued attributes are replaced to avoid error text leaks.
	DisableErrorRedaction bool
}
