package gocron

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/gomnium/gomnium/scheduler"
)

// Exercise the real engine on demand, without adding a public RunNow API or
// relying on short scheduled intervals. Tests wait for task/observer signals.
func trigger(t *testing.T, p *provider, id scheduler.JobID) {
	t.Helper()
	p.mu.Lock()
	job := p.jobs[id].job
	p.mu.Unlock()
	must(t, job.RunNow())
}
func jobInfo(t *testing.T, p *provider, id scheduler.JobID) scheduler.JobInfo {
	t.Helper()
	info, err := p.Job(id)
	must(t, err)
	return info
}
func schedulerInfo(t *testing.T, p *provider) scheduler.SchedulerInfo {
	t.Helper()
	info, err := p.Info()
	must(t, err)
	return info
}
func completed(t *testing.T, p *provider, id scheduler.JobID, count uint64) scheduler.JobInfo {
	t.Helper()
	var info scheduler.JobInfo
	eventually(t, func() bool { info = jobInfo(t, p, id); return info.RunCount == count && info.Running == 0 })
	return info
}

func TestMonitoringAndExecutionResults(t *testing.T) {
	events := make(chan scheduler.Failure, 10)
	p, clock := makeProvider(t, Options{ErrorHandler: func(f scheduler.Failure) { events <- f }}, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if got := schedulerInfo(t, p); got != (scheduler.SchedulerInfo{Status: scheduler.Created}) {
		t.Fatal(got)
	}
	actions := make(chan func(context.Context) error, 1)
	id, err := p.Add(scheduler.JobSpec{Name: "controlled", Schedule: scheduler.Interval(time.Hour)}, func(ctx context.Context) error { return (<-actions)(ctx) })
	must(t, err)
	other, err := p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(2 * time.Hour)}, func(context.Context) error { return nil })
	must(t, err)
	before := jobInfo(t, p, id)
	if before.LastOutcome != scheduler.OutcomeUnknown || before.LastError != "" || !before.LastFailedAt.IsZero() || before.LastDuration != 0 {
		t.Fatal(before)
	}
	if got := schedulerInfo(t, p); got.TotalJobs != 2 || !got.NextRun.IsZero() {
		t.Fatal(got)
	}
	must(t, p.Start())
	if got := schedulerInfo(t, p); got.Status != scheduler.Running || got.ActiveExecutions != 0 || !got.NextRun.Equal(clock.Now().Add(time.Hour)) {
		t.Fatal(got)
	}
	firstErr, secondErr := errors.New("first failure"), errors.New("second failure")
	cases := []struct {
		err      error
		panic    bool
		outcome  scheduler.RunOutcome
		failures uint64
		message  string
	}{
		{nil, false, scheduler.OutcomeSuccess, 0, ""},
		{firstErr, false, scheduler.OutcomeFailed, 1, "first failure"},
		{secondErr, false, scheduler.OutcomeFailed, 2, "second failure"},
		{nil, false, scheduler.OutcomeSuccess, 2, "second failure"},
		{context.Canceled, false, scheduler.OutcomeFailed, 3, "context canceled"},
		{nil, true, scheduler.OutcomeFailed, 4, scheduler.ErrPanic.Error()},
		{nil, false, scheduler.OutcomeSuccess, 4, scheduler.ErrPanic.Error()},
	}
	var failureAt time.Time
	for i, tc := range cases {
		clock.Advance(time.Minute)
		actions <- func(context.Context) error {
			if tc.panic {
				panic("private panic payload")
			}
			return tc.err
		}
		trigger(t, p, id)
		info := completed(t, p, id, uint64(i+1))
		if info.LastOutcome != tc.outcome || info.FailureCount != tc.failures || info.LastError != tc.message || info.CancellationCount != 0 {
			t.Fatal(info)
		}
		if info.LastDuration <= 0 || info.LastDuration > time.Minute {
			t.Fatalf("duration includes schedule time: %v", info.LastDuration)
		}
		if !info.LastCompleted.Equal(clock.Now()) {
			t.Fatal(info.LastCompleted, clock.Now())
		}
		if tc.outcome == scheduler.OutcomeFailed {
			failureAt = clock.Now()
			event := await(t, events)
			if event.JobID != id || (tc.err != nil && event.Err != tc.err) || (tc.panic && !errors.Is(event.Err, scheduler.ErrPanic)) {
				t.Fatal(event)
			}
		}
		if !info.LastFailedAt.Equal(failureAt) {
			t.Fatal(info.LastFailedAt, failureAt)
		}
	}
	must(t, p.Remove(other))
	must(t, p.Stop(context.Background()))
	if got := schedulerInfo(t, p); got.Status != scheduler.Stopped || got.ActiveExecutions != 0 || got.TotalJobs != 1 || !got.NextRun.IsZero() {
		t.Fatal(got)
	}
	must(t, p.Start())
	must(t, p.Shutdown(context.Background()))
	if got := schedulerInfo(t, p); got != (scheduler.SchedulerInfo{Status: scheduler.Closed}) {
		t.Fatal(got)
	}
}

func TestOverlappingTasksFinishOutOfOrder(t *testing.T) {
	p, clock := makeProvider(t, Options{ErrorHandler: func(scheduler.Failure) {}}, time.Now())
	var calls atomic.Int32
	entered := make(chan int, 2)
	releases := []chan struct{}{make(chan struct{}), make(chan struct{})}
	for _, ch := range releases {
		defer close(ch)
	}
	id, err := p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(time.Hour)}, func(context.Context) error {
		index := int(calls.Add(1)) - 1
		entered <- index
		<-releases[index]
		if index == 0 {
			return errors.New("older start, later failure")
		}
		return nil
	})
	must(t, err)
	must(t, p.Start())
	trigger(t, p, id)
	if await(t, entered) != 0 {
		t.Fatal("first admission")
	}
	trigger(t, p, id)
	if await(t, entered) != 1 {
		t.Fatal("second admission")
	}
	info := schedulerInfo(t, p)
	if info.ActiveJobs != 1 || info.ActiveExecutions != 2 {
		t.Fatal(info)
	}
	if got := jobInfo(t, p, id); got.Running != 2 || got.RunCount != 2 || got.LastOutcome != scheduler.OutcomeUnknown {
		t.Fatal(got)
	}
	clock.Advance(time.Minute)
	releases[1] <- struct{}{}
	eventually(t, func() bool { return jobInfo(t, p, id).Running == 1 })
	if got := jobInfo(t, p, id); got.LastOutcome != scheduler.OutcomeSuccess || !got.LastCompleted.Equal(clock.Now()) {
		t.Fatal(got)
	}
	clock.Advance(time.Minute)
	releases[0] <- struct{}{}
	got := completed(t, p, id, 2)
	if got.LastOutcome != scheduler.OutcomeFailed || got.FailureCount != 1 || got.LastError != "older start, later failure" || !got.LastCompleted.Equal(clock.Now()) || !got.LastFailedAt.Equal(clock.Now()) {
		t.Fatal(got)
	}
}

func TestSlowFormatterCannotRegressCompletionHistory(t *testing.T) {
	for _, laterFailure := range []bool{false, true} {
		t.Run(fmt.Sprint(laterFailure), func(t *testing.T) {
			firstErr := errors.New("earlier failure")
			laterErr := errors.New("later failure")
			formatting := make(chan struct{})
			release := make(chan struct{})
			defer close(release)
			p, clock := makeProvider(t, Options{ErrorHandler: func(scheduler.Failure) {}, ErrorMessage: func(err error) string {
				if err == firstErr {
					close(formatting)
					<-release
				}
				return err.Error()
			}}, time.Now())
			var calls atomic.Int32
			id, err := p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(time.Hour)}, func(context.Context) error {
				if calls.Add(1) == 1 {
					return firstErr
				}
				if laterFailure {
					return laterErr
				}
				return nil
			})
			must(t, err)
			must(t, p.Start())
			trigger(t, p, id)
			await(t, formatting)
			firstFinished := clock.Now()
			clock.Advance(time.Minute)
			trigger(t, p, id)
			eventually(t, func() bool {
				got := jobInfo(t, p, id)
				return got.RunCount == 2 && got.Running == 1 && got.LastOutcome != scheduler.OutcomeUnknown
			})
			later := jobInfo(t, p, id)
			if !later.LastCompleted.Equal(clock.Now()) {
				t.Fatal(later)
			}
			release <- struct{}{}
			final := completed(t, p, id, 2)
			if final.LastCompleted != later.LastCompleted || final.LastOutcome != later.LastOutcome || final.LastDuration != later.LastDuration {
				t.Fatal(final, later)
			}
			if laterFailure {
				if final.LastError != laterErr.Error() || final.LastFailedAt != later.LastCompleted || final.FailureCount != 2 {
					t.Fatal(final)
				}
			} else if final.LastError != firstErr.Error() || !final.LastFailedAt.Equal(firstFinished) || final.FailureCount != 1 {
				t.Fatal(final)
			}
		})
	}
}

type brokenMessage struct{}

func (brokenMessage) Error() string { panic("private Error panic") }

func TestPreparedErrorMessages(t *testing.T) {
	cases := []struct {
		name      string
		err       error
		formatter func(error) string
		want      string
	}{
		{"default", errors.New("useful error"), nil, "useful error"},
		{"empty default", errors.New(""), nil, "job execution failed"},
		{"redacted", errors.New("token=private"), func(error) string { return "redacted" }, "redacted"},
		{"empty sanitizer", errors.New("token=private"), func(error) string { return "" }, ""},
		{"panic sanitizer", errors.New("token=private"), func(error) string { panic("secret") }, "job error message unavailable"},
		{"broken Error", brokenMessage{}, nil, "job error message unavailable"},
		{"long ASCII", errors.New(strings.Repeat("x", 100000)), nil, strings.Repeat("x", scheduler.MaxErrorMessageBytes)},
		{"UTF8 boundary", errors.New(strings.Repeat("x", 2047) + "€private"), nil, strings.Repeat("x", 2047)},
		{"invalid UTF8", errors.New("hello\xffworld"), nil, "hello\uFFFDworld"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			events := make(chan scheduler.Failure, 1)
			p, _ := makeProvider(t, Options{ErrorMessage: tc.formatter}, time.Now())
			// Set the immutable handler before starting any work so the closure can use p.
			p.handler = func(f scheduler.Failure) { _ = schedulerInfo(t, p); events <- f }
			id, err := p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(time.Hour)}, func(context.Context) error { return tc.err })
			must(t, err)
			must(t, p.Start())
			trigger(t, p, id)
			event := await(t, events)
			if event.Err != tc.err {
				t.Fatal("observer lost original error identity")
			}
			got := completed(t, p, id, 1)
			if got.FailureCount != 1 || got.LastOutcome != scheduler.OutcomeFailed || got.LastFailedAt.IsZero() || got.LastError != tc.want || len(got.LastError) > scheduler.MaxErrorMessageBytes || !utf8.ValidString(got.LastError) {
				t.Fatalf("bad prepared diagnostic for %s", tc.name)
			}
		})
	}
}

func TestCancellationClassification(t *testing.T) {
	for _, operation := range []string{"stop", "shutdown"} {
		for _, taskError := range []string{"cancel", "wrapped", "application", "mixed", "nil"} {
			t.Run(operation+"/"+taskError, func(t *testing.T) {
				observed := make(chan scheduler.Failure, 2)
				holdObserver := make(chan struct{})
				defer close(holdObserver)
				p, clock := makeProvider(t, Options{ErrorHandler: func(f scheduler.Failure) { observed <- f; <-holdObserver }}, time.Now())
				entered := make(chan struct{})
				id, err := p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(time.Hour)}, func(ctx context.Context) error {
					close(entered)
					<-ctx.Done()
					switch taskError {
					case "cancel":
						return ctx.Err()
					case "wrapped":
						return fmt.Errorf("work stopped: %w", ctx.Err())
					case "application":
						return errors.New("application failure during shutdown")
					case "mixed":
						return fmt.Errorf("work failed: %w", errors.Join(ctx.Err(), errors.New("application failure")))
					default:
						return nil
					}
				})
				must(t, err)
				must(t, p.Start())
				trigger(t, p, id)
				await(t, entered)
				caller, cancel := context.WithCancel(context.Background())
				defer cancel()
				done := make(chan error, 1)
				go func() {
					if operation == "stop" {
						done <- p.Stop(caller)
					} else {
						done <- p.Shutdown(caller)
					}
				}()
				if taskError != "nil" {
					await(t, observed)
					cancel()
					if err := await(t, done); !errors.Is(err, context.Canceled) {
						t.Fatal(err)
					}
					got := jobInfo(t, p, id)
					want := scheduler.OutcomeFailed
					if taskError == "cancel" || taskError == "wrapped" {
						want = scheduler.OutcomeCancelled
					}
					if got.LastOutcome != want {
						t.Fatal(got)
					}
					if want == scheduler.OutcomeCancelled {
						if got.FailureCount != 0 || got.CancellationCount != 1 || got.LastError != "" || !got.LastFailedAt.IsZero() {
							t.Fatal(got)
						}
					} else if got.FailureCount != 1 || got.CancellationCount != 0 || !got.LastFailedAt.Equal(clock.Now()) {
						t.Fatal(got)
					}
					info := schedulerInfo(t, p)
					expected := scheduler.Stopping
					if operation == "shutdown" {
						expected = scheduler.ShuttingDown
					}
					if info.Status != expected || info.ActiveExecutions != 1 || info.ActiveJobs != 1 || !info.NextRun.IsZero() {
						t.Fatal(info)
					}
					holdObserver <- struct{}{}
				} else {
					must(t, await(t, done))
				}
				if operation == "stop" {
					must(t, p.Stop(context.Background()))
					got := jobInfo(t, p, id)
					if taskError == "nil" && got.LastOutcome != scheduler.OutcomeSuccess {
						t.Fatal(got)
					}
					must(t, p.Start())
				}
				must(t, p.Shutdown(context.Background()))
				if info := schedulerInfo(t, p); info != (scheduler.SchedulerInfo{Status: scheduler.Closed}) {
					t.Fatal(info)
				}
			})
		}
	}
}

func TestInfoIncludesRemovedExecutions(t *testing.T) {
	p, _ := makeProvider(t, Options{}, time.Now())
	entered := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	id, err := p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(time.Hour)}, func(context.Context) error { close(entered); <-release; return nil })
	must(t, err)
	must(t, p.Start())
	trigger(t, p, id)
	await(t, entered)
	must(t, p.Remove(id))
	info := schedulerInfo(t, p)
	if info.TotalJobs != 0 || info.ActiveJobs != 0 || info.ActiveExecutions != 1 {
		t.Fatal(info)
	}
	caller, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- p.Shutdown(caller) }()
	eventually(t, func() bool { return p.Status() == scheduler.ShuttingDown })
	cancel()
	if err := await(t, done); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if info := schedulerInfo(t, p); info.Status != scheduler.ShuttingDown || info.ActiveExecutions != 1 {
		t.Fatal(info)
	}
	release <- struct{}{}
	must(t, p.Shutdown(context.Background()))
}

func TestConcurrentMonitoring(t *testing.T) {
	p, _ := makeProvider(t, Options{ErrorHandler: func(scheduler.Failure) {}}, time.Now())
	entered := make(chan struct{}, 20)
	id, err := p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(time.Hour)}, func(context.Context) error { entered <- struct{}{}; return errors.New("failure") })
	must(t, err)
	must(t, p.Start())
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for i := 0; i < 4; i++ {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				_ = schedulerInfo(t, p)
				_, err := p.Jobs()
				if err != nil {
					t.Error(err)
				}
				_ = jobInfo(t, p, id)
			}
		})
	}
	for i := 0; i < 20; i++ {
		trigger(t, p, id)
		await(t, entered)
		temporary, err := p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(time.Hour)}, func(context.Context) error { return nil })
		must(t, err)
		must(t, p.Remove(temporary))
	}
	close(stop)
	wg.Wait()
	final := completed(t, p, id, 20)
	if final.FailureCount != 20 || final.CancellationCount != 0 {
		t.Fatal(final)
	}
}

func TestCancellationRetainsFailureHistory(t *testing.T) {
	p, clock := makeProvider(t, Options{ErrorHandler: func(scheduler.Failure) {}}, time.Now())
	var calls atomic.Int32
	entered := make(chan struct{}, 1)
	id, err := p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(time.Hour)}, func(ctx context.Context) error {
		switch calls.Add(1) {
		case 1:
			return errors.New("retained failure")
		case 2:
			entered <- struct{}{}
			<-ctx.Done()
			return ctx.Err()
		default:
			return nil
		}
	})
	must(t, err)
	must(t, p.Start())
	trigger(t, p, id)
	failed := completed(t, p, id, 1)
	clock.Advance(time.Minute)
	trigger(t, p, id)
	await(t, entered)
	must(t, p.Stop(context.Background()))
	cancelled := jobInfo(t, p, id)
	if !cancelled.LastSucceededAt.IsZero() || cancelled.Interval != time.Hour || cancelled.ScheduledSince.IsZero() || cancelled.LastOutcome != scheduler.OutcomeCancelled || cancelled.FailureCount != 1 || cancelled.CancellationCount != 1 || cancelled.LastError != failed.LastError || cancelled.LastFailedAt != failed.LastFailedAt {
		t.Fatal(cancelled)
	}
	must(t, p.Start())
	trigger(t, p, id)
	success := completed(t, p, id, 3)
	if !success.LastSucceededAt.Equal(success.LastCompleted) || !success.ScheduledSince.After(cancelled.ScheduledSince) || success.LastOutcome != scheduler.OutcomeSuccess || success.LastError != failed.LastError || success.LastFailedAt != failed.LastFailedAt || success.CancellationCount != 1 {
		t.Fatal(success)
	}
}

func TestDurationExcludesScheduleClockAndHooks(t *testing.T) {
	var p *provider
	entered := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	formatting := make(chan struct{})
	releaseFormatter := make(chan struct{})
	defer close(releaseFormatter)
	lowerBound := make(chan time.Duration, 1)
	p, clock := makeProvider(t, Options{ErrorHandler: func(scheduler.Failure) {}, ErrorMessage: func(err error) string {
		// Results/counters are published before preparation; formatter runs unlocked.
		info := schedulerInfo(t, p)
		if info.ActiveExecutions != 1 {
			t.Error(info)
		}
		close(formatting)
		<-releaseFormatter
		return err.Error()
	}}, time.Now())
	id, err := p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(time.Hour)}, func(context.Context) error {
		began := time.Now()
		close(entered)
		<-release
		lowerBound <- time.Since(began)
		return errors.New("failure")
	})
	must(t, err)
	must(t, p.Start())
	before := time.Now()
	trigger(t, p, id)
	await(t, entered)
	clock.Advance(30 * time.Minute)
	release <- struct{}{}
	innerDuration := await(t, lowerBound)
	await(t, formatting)
	during := jobInfo(t, p, id)
	// Accounting is visible while the formatter is deliberately blocked; the
	// diagnostic pair remains absent until preparation finishes.
	if during.LastError != "" || !during.LastFailedAt.IsZero() {
		t.Fatal(during)
	}
	if during.LastOutcome != scheduler.OutcomeFailed || during.FailureCount != 1 || during.LastDuration < innerDuration || during.LastDuration > time.Since(before) || during.LastDuration >= time.Minute {
		t.Fatal(during.LastDuration, innerDuration)
	}
	clock.Advance(time.Minute)
	releaseFormatter <- struct{}{}
	final := completed(t, p, id, 1)
	if final.LastDuration != during.LastDuration || !final.LastCompleted.Equal(during.LastCompleted) || !final.LastFailedAt.Equal(during.LastCompleted) {
		t.Fatal(final, during)
	}
}
