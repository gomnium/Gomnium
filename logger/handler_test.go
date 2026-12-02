package logger_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"testing"
	"testing/slogtest"
)

// Test-only custom forwarding handlers obey the same native contract required
// of external implementations. No new production handler is needed for fan-out.
func TestContextHandlerStandardContract(t *testing.T) {
	var output bytes.Buffer
	var enabled, handled context.Context
	calls := 0
	h := contextHandler{slog.NewJSONHandler(&output, nil), &enabled, &handled, &calls}
	err := slogtest.TestHandler(h, func() []map[string]any {
		var records []map[string]any
		decoder := json.NewDecoder(&output)
		for decoder.More() {
			var entry map[string]any
			if err := decoder.Decode(&entry); err != nil {
				t.Fatal(err)
			}
			records = append(records, entry)
		}
		return records
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls == 0 || enabled == nil || handled == nil {
		t.Fatal("handler not invoked")
	}
}
