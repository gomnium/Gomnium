package gocron

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"runtime/pprof"
	"strings"
	"sync"
	"testing"
	"time"

	engine "github.com/go-co-op/gocron/v2"
	"github.com/gomnium/gomnium/registry"
	"github.com/gomnium/gomnium/scheduler"
	"github.com/gomnium/gomnium/scheduler/schedulertest"
	"github.com/jonboulle/clockwork"
)

func TestContract(t *testing.T) {
	schedulertest.Run(t, func(t *testing.T) scheduler.Provider {
		t.Helper()
		p, err := New(Options{})
		if err != nil {
			t.Fatal(err)
		}
		return p
	})
}

func makeProvider(t *testing.T, options Options, now time.Time) (*provider, *clockwork.FakeClock) {
	t.Helper()
	clock := clockwork.NewFakeClockAt(now)
	p, err := newProvider(options, clock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := p.Shutdown(ctx); err != nil {
			t.Error(err)
		}
	})
	return p, clock
}
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func await[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(3 * time.Second):
		t.Fatal("callback timeout")
		var zero T
		return zero
	}
}
func eventually(t *testing.T, f func() bool) {
	t.Helper()
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for {
		if f() {
			return
		}
		select {
		case <-tick.C:
		case <-deadline.C:
			t.Fatal("condition timeout")
		}
	}
}

func TestOptions(t *testing.T) {
	vienna, err := time.LoadLocation("Europe/Vienna")
	must(t, err)
	for _, o := range []Options{{}, {Location: time.UTC}, {Location: vienna, MaxConcurrent: 2}} {
		p, err := New(o)
		must(t, err)
		must(t, p.Shutdown(context.Background()))
	}
	for _, o := range []Options{{MaxConcurrent: -1}, {Location: time.Local}, {Location: time.FixedZone("custom", 3600)}, {Location: time.FixedZone("Europe/Vienna", 0)}} {
		p, err := New(o)
		if p != nil || !errors.Is(err, registry.ErrInvalidOptions) {
			t.Fatalf("%v %v", p, err)
		}
	}
	for _, data := range []map[string]any{{}, {"location": "Europe/Vienna", "max_concurrent": 2}} {
		p, err := scheduler.New(Name, data)
		must(t, err)
		must(t, p.Shutdown(context.Background()))
	}
	for _, data := range []map[string]any{{"unknown": true}, {"location": false}, {"location": ""}, {"location": "Local"}, {"location": "missing/zone"}, {"max_concurrent": "2"}, {"max_concurrent": -1}, {"error_message": "unsupported"}} {
		_, err := scheduler.New(Name, data)
		if !errors.Is(err, registry.ErrInvalidOptions) {
			t.Fatal(err)
		}
	}
}

func TestFailuresAndFreshContexts(t *testing.T) {
	expected := errors.New("private task failure")
	failures := make(chan scheduler.Failure, 10)
	p, clock := makeProvider(t, Options{ErrorHandler: func(f scheduler.Failure) { failures <- f }}, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	contexts := make(chan context.Context, 10)
	id, err := p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(time.Second)}, func(ctx context.Context) error { contexts <- ctx; return expected })
	must(t, err)
	panicID, err := p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(time.Second)}, func(context.Context) error { panic("secret panic payload") })
	must(t, err)
	healthy := make(chan struct{}, 10)
	_, err = p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(time.Second)}, func(context.Context) error { healthy <- struct{}{}; return nil })
	must(t, err)
	must(t, p.Start())
	clock.Advance(time.Second)
	got := map[scheduler.JobID]error{}
	for i := 0; i < 2; i++ {
		f := await(t, failures)
		got[f.JobID] = f.Err
	}
	if !errors.Is(got[id], expected) || !errors.Is(got[panicID], scheduler.ErrPanic) {
		t.Fatal(got)
	}
	await(t, healthy)
	first := await(t, contexts)
	eventually(t, func() bool { info, err := p.Job(id); must(t, err); return info.Running == 0 })
	select {
	case <-first.Done():
	default:
		t.Error("execution context remains live")
	}
	// Wait for gocron to install the subsequent timer before advancing its clock.
	eventually(t, func() bool { info, err := p.Job(id); must(t, err); return info.NextRun.After(clock.Now()) })
	clock.Advance(time.Second)
	second := await(t, contexts)
	if first == second {
		t.Fatal("shared execution context")
	}
	must(t, p.Stop(context.Background()))
	info, err := p.Job(id)
	must(t, err)
	if info.RunCount != 2 || info.FailureCount != 2 || info.LastStarted.IsZero() || info.LastCompleted.IsZero() {
		t.Error(info)
	}
}

func TestObserverPanicAndDefaultLogging(t *testing.T) {
	var output bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&output, nil)))
	defer slog.SetDefault(previous)
	for _, handler := range []func(scheduler.Failure){nil, func(scheduler.Failure) { panic("observer secret") }} {
		p, clock := makeProvider(t, Options{ErrorHandler: handler}, time.Now())
		_, err := p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(time.Second)}, func(context.Context) error { return errors.New("task secret") })
		must(t, err)
		must(t, p.Start())
		clock.Advance(time.Second)
		eventually(t, func() bool {
			jobs, err := p.Jobs()
			must(t, err)
			return jobs[0].FailureCount == 1 && jobs[0].Running == 0
		})
		must(t, p.Shutdown(context.Background()))
	}
	if !strings.Contains(output.String(), "scheduled task failed") || !strings.Contains(output.String(), "error handler panicked") || strings.Contains(output.String(), "secret") {
		t.Fatal(output.String())
	}
}

func TestRemovalCancelsRunningTask(t *testing.T) {
	p, clock := makeProvider(t, Options{}, time.Now())
	entered := make(chan struct{})
	cancelled := make(chan struct{})
	id, err := p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(time.Second)}, func(ctx context.Context) error { close(entered); <-ctx.Done(); close(cancelled); return nil })
	must(t, err)
	must(t, p.Start())
	clock.Advance(time.Second)
	await(t, entered)
	must(t, p.Remove(id))
	await(t, cancelled)
	if _, err := p.Job(id); !errors.Is(err, scheduler.ErrNotFound) {
		t.Fatal(err)
	}
	must(t, p.Stop(context.Background()))
	must(t, p.Start())
	clock.Advance(time.Hour)
	must(t, p.Stop(context.Background()))
}

func TestGlobalLimitAndOverlap(t *testing.T) {
	for _, limit := range []int{0, 1} {
		t.Run(string(rune('0'+limit)), func(t *testing.T) {
			p, clock := makeProvider(t, Options{MaxConcurrent: limit}, time.Now())
			entered := make(chan struct{}, 10)
			release := make(chan struct{})
			defer close(release)
			task := func(ctx context.Context) error { entered <- struct{}{}; <-ctx.Done(); return nil }
			id, err := p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(time.Second)}, task)
			must(t, err)
			must(t, p.Start())
			clock.Advance(time.Second)
			await(t, entered)
			eventually(t, func() bool { info, err := p.Job(id); must(t, err); return info.NextRun.After(clock.Now()) })
			clock.Advance(time.Second)
			if limit == 0 {
				await(t, entered)
				info, err := p.Job(id)
				must(t, err)
				if info.Running != 2 {
					t.Error(info)
				}
			} else {
				select {
				case <-entered:
					t.Fatal("global limit exceeded")
				case <-time.After(20 * time.Millisecond):
				}
			}
			must(t, p.Stop(context.Background()))
		})
	}
}

func TestOnceRetainsMetadataAndDoesNotReplay(t *testing.T) {
	p, clock := makeProvider(t, Options{}, time.Now())
	ran := make(chan struct{}, 5)
	id, err := p.Add(scheduler.JobSpec{Schedule: scheduler.OnceAt(clock.Now().Add(time.Second))}, func(context.Context) error { ran <- struct{}{}; return nil })
	must(t, err)
	must(t, p.Start())
	clock.Advance(time.Second)
	await(t, ran)
	eventually(t, func() bool {
		info, err := p.Job(id)
		must(t, err)
		return info.Running == 0 && info.RunCount == 1 && info.NextRun.IsZero()
	})
	// Let gocron finish its own completion bookkeeping before stopping.
	eventually(t, func() bool {
		next, err := p.jobs[id].job.NextRun()
		return errors.Is(err, engine.ErrJobNotFound) || (err == nil && next.IsZero())
	})
	must(t, p.Stop(context.Background()))
	must(t, p.Start())
	clock.Advance(time.Hour)
	must(t, p.Stop(context.Background()))
	info, err := p.Job(id)
	must(t, err)
	if info.RunCount != 1 {
		t.Fatal(info)
	}
	must(t, p.Remove(id))
}

func TestShutdownWaitsForRemovedTasks(t *testing.T) {
	p, clock := makeProvider(t, Options{}, time.Now())
	entered := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	id, err := p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(time.Second)}, func(context.Context) error { close(entered); <-release; return nil })
	must(t, err)
	must(t, p.Start())
	clock.Advance(time.Second)
	await(t, entered)
	must(t, p.Remove(id))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := p.Shutdown(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if p.Status() != scheduler.ShuttingDown {
		t.Fatal(p.Status())
	}
	release <- struct{}{}
	must(t, p.Shutdown(context.Background()))
}

func TestInspectionFromCallbackDuringStop(t *testing.T) {
	p, clock := makeProvider(t, Options{}, time.Now())
	entered := make(chan struct{})
	inspected := make(chan struct{})
	_, err := p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(time.Second)}, func(ctx context.Context) error {
		close(entered)
		<-ctx.Done()
		_, err := p.Jobs()
		if err != nil {
			t.Error(err)
		}
		_ = p.Status()
		close(inspected)
		return nil
	})
	must(t, err)
	must(t, p.Start())
	clock.Advance(time.Second)
	await(t, entered)
	must(t, p.Stop(context.Background()))
	await(t, inspected)
}

func TestConcurrentShutdownWithRegistration(t *testing.T) {
	p, _ := makeProvider(t, Options{}, time.Now())
	must(t, p.Start())
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Go(func() {
			for j := 0; j < 20; j++ {
				id, err := p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(time.Hour)}, func(context.Context) error { return nil })
				if err != nil && !errors.Is(err, scheduler.ErrClosed) {
					t.Error(err)
				}
				if err == nil {
					err = p.Remove(id)
					if err != nil && !errors.Is(err, scheduler.ErrClosed) {
						t.Error(err)
					}
				}
				_, err = p.Jobs()
				if err != nil && !errors.Is(err, scheduler.ErrClosed) {
					t.Error(err)
				}
			}
		})
	}
	wg.Go(func() { must(t, p.Shutdown(context.Background())) })
	wg.Wait()
}

func TestDeadlineBoundsAdmission(t *testing.T) {
	p, _ := makeProvider(t, Options{}, time.Now())
	p.mu.Lock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	err := p.Shutdown(ctx)
	cancel()
	p.mu.Unlock()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if p.Status() != scheduler.Created {
		t.Fatal(p.Status())
	}
}

func TestSingletonSkipsWithoutBacklog(t *testing.T) {
	p, clock := makeProvider(t, Options{}, time.Now())
	entered := make(chan struct{}, 10)
	release := make(chan struct{})
	defer close(release)
	id, err := p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(time.Second), Singleton: true}, func(ctx context.Context) error {
		entered <- struct{}{}
		select {
		case <-release:
		case <-ctx.Done():
		}
		return nil
	})
	must(t, err)
	must(t, p.Start())
	clock.Advance(time.Second)
	await(t, entered)
	waitTimer := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		must(t, clock.BlockUntilContext(ctx, 1))
	}
	for i := 0; i < 3; i++ {
		waitTimer()
		clock.Advance(time.Second)
	}
	waitTimer()

	info, err := p.Job(id)
	must(t, err)
	if info.RunCount != 1 || info.Running != 1 {
		t.Fatal(info)
	}
	release <- struct{}{}
	eventually(t, func() bool { info, err := p.Job(id); must(t, err); return info.Running == 0 })
	select {
	case <-entered:
		t.Fatal("queued singleton backlog")
	case <-time.After(10 * time.Millisecond):
	}
	must(t, p.Stop(context.Background()))
}

func TestRepeatedConstructionReleasesEngineResources(t *testing.T) {
	engineFrames := func() int {
		var buffer bytes.Buffer
		if err := pprof.Lookup("goroutine").WriteTo(&buffer, 2); err != nil {
			t.Fatal(err)
		}
		return bytes.Count(buffer.Bytes(), []byte("github.com/go-co-op/gocron/v2."))
	}
	baseline := engineFrames()
	for i := 0; i < 20; i++ {
		p, err := New(Options{})
		must(t, err)
		_, err = p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(time.Hour)}, func(context.Context) error { return nil })
		must(t, err)
		if i%2 == 0 {
			must(t, p.Start())
			must(t, p.Stop(context.Background()))
			must(t, p.Start())
		}
		must(t, p.Shutdown(context.Background()))
	}
	eventually(t, func() bool { return engineFrames() <= baseline })
}
