package slog

import (
	"log/slog"
	"strings"

	"github.com/gomnium/gomnium/logger"
)

// replacement is called by the native handler after LogValuer resolution, for
// leaves including those attached with With. It never formats a redacted error.
func replacement(keys map[string]bool, redactErrors bool) func([]string, slog.Attr) slog.Attr {
	return func(groups []string, a slog.Attr) slog.Attr {
		sensitive := keys[strings.ToLower(a.Key)]
		for _, group := range groups {
			sensitive = sensitive || keys[strings.ToLower(group)]
		}
		if redactErrors && a.Value.Kind() == slog.KindAny {
			_, isError := a.Value.Any().(error)
			sensitive = sensitive || isError
		}
		if sensitive {
			return slog.String(a.Key, "[REDACTED]")
		}
		// Rewrite top-level level attributes typed as slog.Level. Grouped values
		// keep their native representation; avoid duplicate reserved user keys.
		if len(groups) == 0 && a.Key == slog.LevelKey && a.Value.Kind() == slog.KindAny {
			if level, ok := a.Value.Any().(slog.Level); ok && level == logger.LevelTrace {
				return slog.String(a.Key, "TRACE")
			}
		}
		return a
	}
}
