package gocron

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	engine "github.com/go-co-op/gocron/v2"
	"github.com/gomnium/gomnium/scheduler"
)

type emptyJoin struct{}

func (emptyJoin) Error() string   { return "empty join" }
func (emptyJoin) Unwrap() []error { return nil }

type emptyWrap struct{}

func (emptyWrap) Error() string { return "empty wrap" }
func (emptyWrap) Unwrap() error { return nil }

func TestCancellationErrors(t *testing.T) {
	for _, tc := range []struct {
		err, cause error
		want       bool
	}{
		{nil, context.Canceled, false}, {context.Canceled, nil, false},
		{context.Canceled, context.Canceled, true}, {context.DeadlineExceeded, context.Canceled, false},
		{fmt.Errorf("work: %w", context.DeadlineExceeded), context.DeadlineExceeded, true},
		{errors.Join(context.Canceled, fmt.Errorf("nested: %w", context.Canceled)), context.Canceled, true},
		{errors.Join(context.Canceled, errors.New("application failure")), context.Canceled, false},
		{emptyJoin{}, context.Canceled, false}, {emptyWrap{}, context.Canceled, false},
	} {
		if got := cancellation(tc.err, tc.cause); got != tc.want {
			t.Errorf("%v vs %v: %v", tc.err, tc.cause, got)
		}
	}
}

type unavailableNextRun struct {
	engine.Job
	err error
}

func (j unavailableNextRun) NextRun() (time.Time, error) { return time.Time{}, j.err }

func TestInspectionFailureReturnsZeroResults(t *testing.T) {
	p, _ := makeProvider(t, Options{}, time.Now())
	id, err := p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(time.Hour)}, func(context.Context) error { return nil })
	must(t, err)
	must(t, p.Start())
	failure := errors.New("engine inspection failed")
	p.mu.Lock()
	p.jobs[id].job = unavailableNextRun{Job: p.jobs[id].job, err: failure}
	p.mu.Unlock()
	info, err := p.Info()
	if info != (scheduler.SchedulerInfo{}) || !errors.Is(err, failure) || !errors.Is(err, scheduler.ErrProvider) {
		t.Fatal(info, err)
	}
	job, err := p.Job(id)
	if job.ID != "" || !errors.Is(err, scheduler.ErrProvider) {
		t.Fatal(job, err)
	}
	jobs, err := p.Jobs()
	if jobs != nil || !errors.Is(err, scheduler.ErrProvider) {
		t.Fatal(jobs, err)
	}
	must(t, p.Stop(context.Background()))
	// Paused/draining inspection avoids engine calls altogether.
	info, err = p.Info()
	must(t, err)
	if info.Status != scheduler.Stopped || info.TotalJobs != 1 || !info.NextRun.IsZero() {
		t.Fatal(info)
	}
}
