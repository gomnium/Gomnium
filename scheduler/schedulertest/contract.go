// Package schedulertest provides reusable, implementation-neutral provider tests.
package schedulertest

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gomnium/gomnium/scheduler"
)

// Run exercises the public provider contract. Factory must return a fresh,
// Created instance. Run owns shutdown, including on test failures. Execution
// checks use synchronization and short intervals with generous bounded waits.
func Run(t *testing.T, factory func(*testing.T) scheduler.Provider) {
	t.Helper()
	fresh := func(t *testing.T) scheduler.Provider {
		t.Helper()
		p := factory(t)
		if p == nil {
			t.Fatal("nil provider")
		}
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			check(t, p.Shutdown(ctx))
		})
		return p
	}
	noop := func(context.Context) error { return nil }
	spec := scheduler.JobSpec{Schedule: scheduler.Interval(time.Hour)}
	t.Run("Lifecycle", func(t *testing.T) {
		p := fresh(t)
		equal(t, p.Status(), scheduler.Created)
		info, err := p.Info()
		check(t, err)
		equal(t, info, scheduler.SchedulerInfo{Status: scheduler.Created})
		check(t, p.Stop(context.Background()))
		check(t, p.Stop(context.Background()))
		equal(t, p.Status(), scheduler.Stopped)
		for i := 0; i < 2; i++ {
			check(t, p.Start())
			check(t, p.Start())
			equal(t, p.Status(), scheduler.Running)
			check(t, p.Stop(context.Background()))
			equal(t, p.Status(), scheduler.Stopped)
		}
		check(t, p.Shutdown(context.Background()))
		check(t, p.Shutdown(context.Background()))
		equal(t, p.Status(), scheduler.Closed)
		info, err = p.Info()
		check(t, err)
		equal(t, info, scheduler.SchedulerInfo{Status: scheduler.Closed})
		is(t, p.Start(), scheduler.ErrClosed)
		is(t, p.Stop(context.Background()), scheduler.ErrClosed)
		_, err = p.Add(scheduler.JobSpec{}, nil)
		is(t, err, scheduler.ErrClosed)
		is(t, p.Remove(""), scheduler.ErrClosed)
		jobs, err := p.Jobs()
		is(t, err, scheduler.ErrClosed)
		if jobs != nil {
			t.Error("closed Jobs must return nil")
		}
		job, err := p.Job("")
		is(t, err, scheduler.ErrClosed)
		equal(t, job, scheduler.JobInfo{})
	})
	t.Run("ShutdownBeforeStart", func(t *testing.T) {
		p := fresh(t)
		check(t, p.Shutdown(context.Background()))
		is(t, p.Start(), scheduler.ErrClosed)
	})
	t.Run("IndependenceAndOwnership", func(t *testing.T) {
		a, b := fresh(t), fresh(t)
		tags := []string{"maintenance", "CaseSensitive"}
		id, err := a.Add(scheduler.JobSpec{Name: "name", Tags: tags, Schedule: spec.Schedule, Singleton: true}, noop)
		check(t, err)
		if id == "" {
			t.Fatal("empty ID")
		}
		tags[0] = "changed"
		other, err := a.Add(spec, noop)
		check(t, err)
		if other == id {
			t.Error("duplicate ID")
		}
		jobs, err := a.Jobs()
		check(t, err)
		if len(jobs) != 2 || !slices.IsSortedFunc(jobs, func(a, b scheduler.JobInfo) int {
			if a.ID < b.ID {
				return -1
			}
			if a.ID > b.ID {
				return 1
			}
			return 0
		}) {
			t.Fatalf("jobs: %#v", jobs)
		}
		info, err := a.Job(id)
		check(t, err)
		equal(t, info.Name, "name")
		equal(t, info.Tags, []string{"maintenance", "CaseSensitive"})
		equal(t, info.Singleton, true)
		equal(t, info.Schedule, scheduler.IntervalKind)
		equal(t, info.RunCount, uint64(0))
		equal(t, info.LastOutcome, scheduler.OutcomeUnknown)
		equal(t, info.LastError, "")
		equal(t, info.LastFailedAt, time.Time{})
		equal(t, info.LastDuration, time.Duration(0))
		overall, err := a.Info()
		check(t, err)
		equal(t, overall, scheduler.SchedulerInfo{Status: scheduler.Created, TotalJobs: 2})
		if !info.NextRun.IsZero() {
			t.Error("next run before start")
		}
		info.Tags[0] = "mutated"
		for i := range jobs {
			if jobs[i].ID == id {
				jobs[i].Tags[0] = "mutated again"
			}
		}
		info, err = a.Job(id)
		check(t, err)
		equal(t, info.Tags[0], "maintenance")
		_, err = b.Job(id)
		is(t, err, scheduler.ErrNotFound)
		jobs, err = b.Jobs()
		check(t, err)
		if jobs == nil || len(jobs) != 0 {
			t.Error(jobs)
		}
		check(t, a.Remove(id))
		is(t, a.Remove(id), scheduler.ErrNotFound)
		_, err = a.Job(id)
		is(t, err, scheduler.ErrNotFound)
		check(t, a.Shutdown(context.Background()))
		check(t, b.Start())
	})
	t.Run("SchedulesAndInvalidRegistration", func(t *testing.T) {
		p := fresh(t)
		at := scheduler.TimeOfDay{Hour: 8, Minute: 30, Second: 15}
		for _, s := range []scheduler.Schedule{scheduler.Interval(time.Second), scheduler.Cron("*/5 * * * *"), scheduler.CronWithSeconds("*/5 * * * * *"), scheduler.DailyAt(at), scheduler.WeeklyAt(at, time.Monday, time.Friday), scheduler.MonthlyAt(at, 15, 31), scheduler.OnceAt(time.Now().Add(time.Hour))} {
			_, err := p.Add(scheduler.JobSpec{Schedule: s}, noop)
			check(t, err)
		}
		before, err := p.Jobs()
		check(t, err)
		for _, s := range []scheduler.Schedule{nil, scheduler.Interval(0), scheduler.Interval(-time.Second), scheduler.Cron("bad"), scheduler.Cron("60 * * * *"), scheduler.Cron("0 0 31 2 *"), scheduler.Cron("* * * * * *"), scheduler.CronWithSeconds("* * * * *"), scheduler.Cron("@daily"), scheduler.Cron("TZ=UTC * * * * *"), scheduler.DailyAt(scheduler.TimeOfDay{Hour: 24}), scheduler.WeeklyAt(at), scheduler.WeeklyAt(at, time.Weekday(7)), scheduler.MonthlyAt(at), scheduler.MonthlyAt(at, 0), scheduler.OnceAt(time.Now().Add(-time.Hour))} {
			id, err := p.Add(scheduler.JobSpec{Schedule: s}, noop)
			is(t, err, scheduler.ErrInvalidSchedule)
			equal(t, id, scheduler.JobID(""))
		}
		_, err = p.Add(spec, nil)
		is(t, err, scheduler.ErrInvalidJob)
		after, err := p.Jobs()
		check(t, err)
		equal(t, len(after), len(before))
	})
	t.Run("ExecutionPauseDynamicChanges", func(t *testing.T) {
		p := fresh(t)
		ran := make(chan context.Context, 32)
		id, err := p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(25 * time.Millisecond)}, func(ctx context.Context) error {
			select {
			case ran <- ctx:
			case <-ctx.Done():
			}
			return nil
		})
		check(t, err)
		select {
		case <-ran:
			t.Fatal("executed before Start")
		case <-time.After(20 * time.Millisecond):
		}
		check(t, p.Start())
		first := receive(t, ran)
		select {
		case <-first.Done():
		case <-time.After(3 * time.Second):
			t.Fatal("execution context not released")
		}
		second := receive(t, ran)
		if first == second {
			t.Error("context reused")
		}
		check(t, p.Stop(context.Background()))
		info, err := p.Job(id)
		check(t, err)
		if info.RunCount < 2 || info.LastStarted.IsZero() || info.LastCompleted.IsZero() || !info.NextRun.IsZero() || info.Running != 0 {
			t.Error(info)
		}
		check(t, p.Start())
		check(t, p.Remove(id))
		once := make(chan struct{}, 1)
		onceID, err := p.Add(scheduler.JobSpec{Schedule: scheduler.OnceAt(time.Now().Add(250 * time.Millisecond))}, func(context.Context) error { once <- struct{}{}; return nil })
		check(t, err)
		receive(t, once)
		check(t, p.Stop(context.Background()))
		info, err = p.Job(onceID)
		check(t, err)
		equal(t, info.RunCount, uint64(1))
		check(t, p.Remove(onceID))
	})
	t.Run("CancellationAndDeadline", func(t *testing.T) {
		p := fresh(t)
		entered := make(chan struct{})
		cancelled := make(chan struct{})
		release := make(chan struct{})
		defer close(release)
		_, err := p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(25 * time.Millisecond), Singleton: true}, func(ctx context.Context) error { close(entered); <-ctx.Done(); close(cancelled); <-release; return nil })
		check(t, err)
		check(t, p.Start())
		receive(t, entered)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel()
		is(t, p.Stop(ctx), context.DeadlineExceeded)
		receive(t, cancelled)
		equal(t, p.Status(), scheduler.Stopping)
		is(t, p.Start(), scheduler.ErrTransition)
		_, err = p.Add(spec, noop)
		is(t, err, scheduler.ErrTransition)
		is(t, p.Remove(""), scheduler.ErrTransition)
		_, err = p.Jobs()
		check(t, err)
		overall, err := p.Info()
		check(t, err)
		equal(t, overall.Status, scheduler.Stopping)
		equal(t, overall.ActiveExecutions, uint64(1))
		equal(t, overall.ActiveJobs, 1)
		ctx2, cancel2 := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel2()
		is(t, p.Shutdown(ctx2), context.DeadlineExceeded)
		equal(t, p.Status(), scheduler.ShuttingDown)
		overall, err = p.Info()
		check(t, err)
		equal(t, overall.Status, scheduler.ShuttingDown)
		equal(t, overall.ActiveExecutions, uint64(1))
		jobs, err := p.Jobs()
		check(t, err)
		equal(t, len(jobs), 1)
		is(t, p.Start(), scheduler.ErrClosed)
		_, err = p.Add(spec, noop)
		is(t, err, scheduler.ErrClosed)
		is(t, p.Remove(""), scheduler.ErrClosed)
		is(t, p.Stop(context.Background()), scheduler.ErrClosed)
		// Release before cleanup's Shutdown waits.
		release <- struct{}{}
		check(t, p.Shutdown(context.Background()))
	})
	t.Run("ContextValidation", func(t *testing.T) {
		p := fresh(t)
		is(t, p.Stop(nil), scheduler.ErrInvalidContext)
		is(t, p.Shutdown(nil), scheduler.ErrInvalidContext)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		is(t, p.Stop(ctx), context.Canceled)
		is(t, p.Shutdown(ctx), context.Canceled)
		equal(t, p.Status(), scheduler.Created)
	})
	t.Run("Singleton", func(t *testing.T) {
		p := fresh(t)
		entered := make(chan struct{}, 10)
		release := make(chan struct{})
		defer close(release)
		_, err := p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(25 * time.Millisecond), Singleton: true}, func(ctx context.Context) error {
			entered <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
			}
			return nil
		})
		check(t, err)
		check(t, p.Start())
		receive(t, entered)
		select {
		case <-entered:
			t.Fatal("singleton overlapped")
		case <-time.After(30 * time.Millisecond):
		}
		check(t, p.Stop(context.Background()))
	})
	t.Run("FailuresAreIsolated", func(t *testing.T) {
		p := fresh(t)
		signals := make(chan struct{}, 20)
		healthy := make(chan struct{}, 20)
		var count atomic.Int32
		id, err := p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(25 * time.Millisecond), Singleton: true}, func(context.Context) error {
			n := count.Add(1)
			if n <= 2 {
				signals <- struct{}{}
			}
			if n == 1 {
				return errors.New("task failed")
			}
			if n == 2 {
				panic("task panic")
			}
			return nil
		})
		check(t, err)
		_, err = p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(25 * time.Millisecond)}, func(context.Context) error {
			select {
			case healthy <- struct{}{}:
			default:
			}
			return nil
		})
		check(t, err)
		check(t, p.Start())
		receive(t, signals)
		receive(t, signals)
		receive(t, healthy)
		check(t, p.Stop(context.Background()))
		info, err := p.Job(id)
		check(t, err)
		equal(t, info.FailureCount, uint64(2))
	})

	t.Run("ResultHistoryAndActivity", func(t *testing.T) {
		p := fresh(t)
		entered := make(chan struct{}, 1)
		results := make(chan error)
		id, err := p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(25 * time.Millisecond), Singleton: true}, func(ctx context.Context) error {
			select {
			case entered <- struct{}{}:
			case <-ctx.Done():
				return ctx.Err()
			}
			select {
			case result := <-results:
				return result
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		check(t, err)
		check(t, p.Start())
		receive(t, entered)
		overall, err := p.Info()
		check(t, err)
		equal(t, overall.Status, scheduler.Running)
		equal(t, overall.TotalJobs, 1)
		equal(t, overall.ActiveJobs, 1)
		equal(t, overall.ActiveExecutions, uint64(1))
		results <- errors.New("retained failure")
		var failed scheduler.JobInfo
		wait(t, func() bool {
			failed, err = p.Job(id)
			check(t, err)
			return failed.LastOutcome == scheduler.OutcomeFailed && !failed.LastFailedAt.IsZero()
		})
		equal(t, failed.FailureCount, uint64(1))
		equal(t, failed.LastError, "retained failure")
		if failed.LastFailedAt.IsZero() || failed.LastDuration <= 0 {
			t.Error(failed)
		}
		receive(t, entered)
		results <- nil
		var success scheduler.JobInfo
		wait(t, func() bool {
			success, err = p.Job(id)
			check(t, err)
			return success.LastOutcome == scheduler.OutcomeSuccess
		})
		equal(t, success.FailureCount, uint64(1))
		equal(t, success.LastError, failed.LastError)
		equal(t, success.LastFailedAt, failed.LastFailedAt)
		check(t, p.Stop(context.Background()))
	})

	t.Run("ConcurrentOperations", func(t *testing.T) {
		p := fresh(t)
		var wg sync.WaitGroup
		for worker := 0; worker < 8; worker++ {
			wg.Go(func() {
				for i := 0; i < 20; i++ {
					id, err := p.Add(scheduler.JobSpec{Name: fmt.Sprint(i), Schedule: spec.Schedule}, noop)
					check(t, err)
					_, err = p.Jobs()
					check(t, err)
					_, err = p.Job(id)
					check(t, err)
					check(t, p.Remove(id))
					_, err = p.Info()
					check(t, err)
				}
			})
		}
		wg.Wait()
		for i := 0; i < 8; i++ {
			wg.Go(func() {
				for j := 0; j < 5; j++ {
					allowed(t, p.Start(), scheduler.ErrTransition)
					check(t, p.Stop(context.Background()))
				}
			})
		}
		wg.Wait()
		for i := 0; i < 8; i++ {
			wg.Go(func() { check(t, p.Shutdown(context.Background())); is(t, p.Start(), scheduler.ErrClosed) })
		}
		wg.Wait()
	})
}

func receive[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for callback")
		var zero T
		return zero
	}
}
func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}
func is(t *testing.T, err, target error) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Errorf("error %v; want %v", err, target)
	}
}
func allowed(t *testing.T, err, target error) {
	t.Helper()
	if err != nil {
		is(t, err, target)
	}
}

func equal(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v; want %#v", got, want)
	}
}

func wait(t *testing.T, ready func() bool) {
	t.Helper()
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for {
		if ready() {
			return
		}
		select {
		case <-tick.C:
		case <-deadline.C:
			t.Fatal("timed out waiting for metadata")
		}
	}
}
