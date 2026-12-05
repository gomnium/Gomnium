package server

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/gomnium/gomnium/scheduler"
)

func TestBorrowedSchedulerOnlyRemovesHostJob(t *testing.T) {
	c := testConfig()
	c.Scheduler.Enabled = true
	p, err := scheduler.New("gocron", map[string]any{})
	must(t, err)
	defer p.Shutdown(t.Context())
	task := func(context.Context) error { return nil }
	spec := scheduler.JobSpec{Name: "maintenance", Schedule: scheduler.Interval(time.Hour)}
	existing, err := p.Add(spec, task)
	must(t, err)
	s := newApp(t, Options{Config: c, Scheduler: p})
	if _, err := s.RegisterJob(spec, task); !errors.Is(err, ErrState) {
		t.Fatal(err)
	}
	must(t, s.Init(t.Context()))
	id, err := s.RegisterJob(spec, task)
	must(t, err)
	must(t, s.Shutdown(t.Context()))
	if _, err = p.Job(id); !errors.Is(err, scheduler.ErrNotFound) {
		t.Fatal("unremoved job", err)
	}
	if _, err = p.Job(existing); err != nil {
		t.Fatal("unrelated job was removed", err)
	}
}
