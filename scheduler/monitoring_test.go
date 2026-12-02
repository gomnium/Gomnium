package scheduler_test

import (
	"github.com/gomnium/gomnium/scheduler"
	"testing"
)

func TestEnumNamesAndIdentities(t *testing.T) {
	statuses := []struct {
		value  scheduler.Status
		name   string
		number uint8
	}{
		{scheduler.Created, "created", 0}, {scheduler.Running, "running", 1}, {scheduler.Stopping, "stopping", 2},
		{scheduler.Stopped, "stopped", 3}, {scheduler.Closed, "closed", 4}, {scheduler.ShuttingDown, "shutting_down", 5}, {scheduler.Status(255), "unknown", 255},
	}
	for _, tc := range statuses {
		if tc.value.String() != tc.name || uint8(tc.value) != tc.number {
			t.Errorf("status %d: %s", tc.value, tc.value)
		}
	}
	for i, name := range []string{"unknown", "interval", "cron", "daily", "weekly", "monthly", "once"} {
		if got := scheduler.ScheduleKind(i).String(); got != name {
			t.Errorf("schedule %d: %s", i, got)
		}
	}
	if got := scheduler.ScheduleKind(255).String(); got != "unknown" {
		t.Fatal(got)
	}
	for i, name := range []string{"unknown", "success", "failed", "cancelled"} {
		if got := scheduler.RunOutcome(i).String(); got != name {
			t.Errorf("outcome %d: %s", i, got)
		}
	}
	if got := scheduler.RunOutcome(255).String(); got != "unknown" {
		t.Fatal(got)
	}
}
