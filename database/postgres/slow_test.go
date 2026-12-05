package postgres

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestSlowQueryHistory(t *testing.T) {
	var output bytes.Buffer
	o := Options{SlowQueryThreshold: time.Second}
	l := o.MonitorSlowQueries(slog.New(slog.NewJSONHandler(&output, nil)))
	fast := l.TraceQueryStart(t.Context(), nil, pgx.TraceQueryStartData{SQL: "SELECT $1", Args: []any{"private"}})
	l.TraceQueryEnd(fast, nil, pgx.TraceQueryEndData{})
	for i := 0; i < 53; i++ {
		sql := "SELECT 'private' FROM employees WHERE id=$1"
		if i == 52 {
			sql = "UPDATE employees SET name=$1"
		}
		ctx := context.WithValue(t.Context(), queryKey{}, queryStart{time.Now().Add(-2 * time.Second), sql})
		l.TraceQueryEnd(ctx, nil, pgx.TraceQueryEndData{Err: errors.New("private")})
	}
	summary := l.Snapshot(false)
	rows := l.Snapshot(true).Recent
	if summary.Count != 53 || summary.ThresholdMs != 1000 || len(summary.Recent) != 0 || len(rows) != 50 ||
		!rows[0].Failed || rows[0].SQL != "UPDATE employees SET name=$1" || rows[1].SQL != "SELECT [redacted] FROM employees WHERE id=$1" {
		t.Fatal("incorrect history or summary")
	}
	if strings.Contains(output.String(), "private") || strings.Contains(output.String(), "employees") {
		t.Fatal("SQL leaked into server log")
	}
	if (&Options{}).MonitorSlowQueries(nil).Snapshot(true) != nil {
		t.Fatal("monitoring enabled by default")
	}
	if _, err := New(Options{URL: "postgres://localhost/test", SlowQueryThreshold: -1}); err == nil {
		t.Fatal("negative threshold accepted")
	}
}

func TestStatementTemplate(t *testing.T) {
	for _, s := range []string{"SELECT $$private$$", "SELECT $tag$private$tag$", "SELECT 1 /* private */", "SET password = 'private'", "SELECT 'unterminated", "SELECT 1; SELECT 2", strings.Repeat("x", 17000)} {
		if statementTemplate(s) != "" {
			t.Fatal("ambiguous statement exposed")
		}
	}
	if statementTemplate(`SELECT "name" FROM "employees" WHERE id=$1 AND salary>123.45 AND name='O''Brien'`) != `SELECT "name" FROM "employees" WHERE id=$1 AND salary>[redacted] AND name=[redacted]` {
		t.Fatal("template")
	}
}
