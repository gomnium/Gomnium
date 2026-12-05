package postgres

import (
	"context"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

const historySize = 50

type SlowQuery struct {
	At         time.Time `json:"at"`
	DurationMs float64   `json:"durationMs"`
	SQL        string    `json:"sql,omitempty"`
	Failed     bool      `json:"failed,omitempty"`
}

type SlowQueryStats struct {
	ThresholdMs float64     `json:"thresholdMs"`
	Count       uint64      `json:"count"`
	Recent      []SlowQuery `json:"recent,omitempty"`
}

// SlowQueryLog belongs to one pool. No parameter values or driver errors are retained.
type SlowQueryLog struct {
	threshold time.Duration
	logger    *slog.Logger
	mu        sync.Mutex
	count     uint64
	recent    [historySize]SlowQuery
}

// MonitorSlowQueries attaches a fresh history before pool construction.
func (o *Options) MonitorSlowQueries(logger *slog.Logger) *SlowQueryLog {
	o.slow = nil
	if o.SlowQueryThreshold > 0 {
		if logger == nil {
			logger = slog.Default()
		}
		o.slow = &SlowQueryLog{threshold: o.SlowQueryThreshold, logger: logger}
	}
	return o.slow
}

func (l *SlowQueryLog) Snapshot(details bool) *SlowQueryStats {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	out := &SlowQueryStats{ThresholdMs: float64(l.threshold) / float64(time.Millisecond), Count: l.count}
	if details {
		for i := uint64(0); i < min(l.count, historySize); i++ {
			out.Recent = append(out.Recent, l.recent[(l.count-1-i)%historySize])
		}
	}
	return out
}

type queryKey struct{}
type queryStart struct {
	at  time.Time
	sql string
}

func (l *SlowQueryLog) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	return context.WithValue(ctx, queryKey{}, queryStart{time.Now(), d.SQL})
}
func (l *SlowQueryLog) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryEndData) {
	start, ok := ctx.Value(queryKey{}).(queryStart)
	if !ok {
		return
	}
	end := time.Now()
	elapsed := end.Sub(start.at)
	if elapsed <= l.threshold {
		return
	}
	q := SlowQuery{At: end.UTC(), DurationMs: float64(elapsed) / float64(time.Millisecond), SQL: statementTemplate(start.sql), Failed: d.Err != nil}
	l.mu.Lock()
	l.recent[l.count%historySize] = q
	l.count++
	l.mu.Unlock()
	l.logger.WarnContext(ctx, "slow database query", "duration_ms", q.DurationMs, "failed", q.Failed)
}

// Only expose ordinary DML. Withhold ambiguous PostgreSQL syntax, comments,
// utility commands and oversized statements rather than leaking literal data.
var dml = regexp.MustCompile(`(?i)^(select|insert|update|delete|with)\b`)
var token = regexp.MustCompile(`^(?:\$[0-9]+|[A-Za-z_][A-Za-z_0-9]*|"[A-Za-z_][A-Za-z_0-9]*"|'(?:[^']|'')*'|[0-9][a-zA-Z_0-9.]*|[ \t\n\r.,():=*+<>!%/|&?\[\]~-])`)

func statementTemplate(sql string) string {
	if len(sql) > 16384 {
		return ""
	}
	sql = strings.TrimSuffix(strings.TrimSpace(sql), ";")
	if !dml.MatchString(sql) || strings.ContainsAny(sql, "\\;") || strings.Contains(sql, "--") || strings.Contains(sql, "/*") {
		return ""
	}
	var out strings.Builder
	for sql != "" {
		t := token.FindString(sql)
		if t == "" {
			return ""
		}
		if t[0] == '\'' || t[0] >= '0' && t[0] <= '9' || strings.EqualFold(t, "true") || strings.EqualFold(t, "false") {
			out.WriteString("[redacted]")
		} else {
			out.WriteString(t)
		}
		sql = sql[len(t):]
	}
	return out.String()
}
