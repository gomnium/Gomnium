package gocron

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	engine "github.com/go-co-op/gocron/v2"
	"github.com/gomnium/gomnium/scheduler"
)

type stopFailure struct {
	engine.Scheduler
	failure  error
	attempts atomic.Int32
	entered  chan struct{}
	release  chan struct{}
}

func (s *stopFailure) StopJobsWithContext(ctx context.Context) error {
	if s.attempts.Add(1) == 1 {
		if s.entered != nil {
			close(s.entered)
			<-s.release
		}
		// Deliberately fail without stopping: the adapter cannot infer engine state.
		return s.failure
	}
	return s.Scheduler.StopJobsWithContext(ctx)
}

func TestEngineStopFailureBlocksRestartUntilConfirmed(t *testing.T) {
	for _, recovery := range []string{"retry", "shutdown"} {
		t.Run(recovery, func(t *testing.T) {
			p, _ := makeProvider(t, Options{}, time.Now())
			id, err := p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(time.Hour)}, func(context.Context) error { return nil })
			must(t, err)
			injected := errors.New("engine stop outcome uncertain")
			failing := &stopFailure{Scheduler: p.engine, failure: injected}
			p.engine = failing
			must(t, p.Start())
			if err := p.Stop(context.Background()); !errors.Is(err, injected) || !errors.Is(err, scheduler.ErrProvider) {
				t.Fatal(err)
			}
			if p.Status() != scheduler.Stopping {
				t.Fatalf("uncertain engine was declared restartable: %v", p.Status())
			}
			if err := p.Start(); !errors.Is(err, scheduler.ErrTransition) {
				t.Fatal(err)
			}
			if _, err := p.Add(scheduler.JobSpec{}, nil); !errors.Is(err, scheduler.ErrTransition) {
				t.Fatal(err)
			}
			if err := p.Remove(id); !errors.Is(err, scheduler.ErrTransition) {
				t.Fatal(err)
			}
			info := schedulerInfo(t, p)
			if info.Status != scheduler.Stopping || info.TotalJobs != 1 || !info.NextRun.IsZero() {
				t.Fatal(info)
			}
			if recovery == "retry" {
				must(t, p.Stop(context.Background()))
				if p.Status() != scheduler.Stopped || failing.attempts.Load() != 2 {
					t.Fatal(p.Status(), failing.attempts.Load())
				}
				must(t, p.Start())
				if p.Status() != scheduler.Running {
					t.Fatal(p.Status())
				}
			} else {
				must(t, p.Shutdown(context.Background()))
				if p.Status() != scheduler.Closed {
					t.Fatal(p.Status())
				}
				if err := p.Start(); !errors.Is(err, scheduler.ErrClosed) {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestShutdownPromotesFailingStop(t *testing.T) {
	p, err := newProvider(Options{}, nil)
	must(t, err)
	injected := errors.New("stop failed")
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := p.Shutdown(ctx); err != nil && !errors.Is(err, injected) {
			t.Error(err)
		}
	})
	failing := &stopFailure{Scheduler: p.engine, failure: injected, entered: make(chan struct{}), release: make(chan struct{})}
	p.engine = failing
	defer close(failing.release)
	must(t, p.Start())
	stopped := make(chan error, 1)
	closed := make(chan error, 1)
	go func() { stopped <- p.Stop(context.Background()) }()
	await(t, failing.entered)
	go func() { closed <- p.Shutdown(context.Background()) }()
	eventually(t, func() bool { return p.Status() == scheduler.ShuttingDown })
	failing.release <- struct{}{}
	for _, result := range []<-chan error{stopped, closed} {
		if err := await(t, result); !errors.Is(err, injected) || !errors.Is(err, scheduler.ErrProvider) {
			t.Fatal(err)
		}
	}
	if p.Status() != scheduler.Closed {
		t.Fatal(p.Status())
	}
	// Repeated shutdown retains the transition's failure result.
	if err := p.Shutdown(context.Background()); !errors.Is(err, injected) {
		t.Fatal(err)
	}
}

type shutdownFailure struct {
	engine.Scheduler
	failure  error
	attempts atomic.Int32
	entered  chan struct{}
	release  chan struct{}
}

func (s *shutdownFailure) ShutdownWithContext(context.Context) error {
	s.attempts.Add(1)
	close(s.entered)
	<-s.release
	// Fail without cleanup: Closed must not imply successful engine shutdown.
	return s.failure
}

func TestEngineShutdownFailureIsTerminal(t *testing.T) {
	for _, stopAlsoFails := range []bool{false, true} {
		name := "shutdown"
		if stopAlsoFails {
			name = "stop_and_shutdown"
		}
		t.Run(name, func(t *testing.T) {
			p, err := newProvider(Options{}, nil)
			must(t, err)
			underlying := p.engine
			// The injected shutdown intentionally leaves the real engine alive.
			// Own its cleanup independently of the terminal provider.
			t.Cleanup(func() {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				must(t, underlying.ShutdownWithContext(ctx))
			})
			stopErr := errors.New("engine stop failed")
			shutdownErr := errors.New("engine shutdown failed")
			failing := &shutdownFailure{Scheduler: underlying, failure: shutdownErr, entered: make(chan struct{}), release: make(chan struct{})}
			release := sync.OnceFunc(func() { close(failing.release) })
			defer release()
			if stopAlsoFails {
				failing.Scheduler = &stopFailure{Scheduler: underlying, failure: stopErr}
			}
			p.engine = failing
			id, err := p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(time.Hour)}, func(context.Context) error { return nil })
			must(t, err)
			must(t, p.Start())
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			first := make(chan error, 1)
			joined := make(chan error, 1)
			go func() { first <- p.Shutdown(ctx) }()
			await(t, failing.entered)
			if p.Status() != scheduler.ShuttingDown {
				t.Fatal(p.Status())
			}
			go func() { joined <- p.Shutdown(ctx) }()
			release()
			result := await(t, first)
			if !errors.Is(result, scheduler.ErrProvider) || !errors.Is(result, shutdownErr) || errors.Is(result, stopErr) != stopAlsoFails {
				t.Fatalf("shutdown errors were not preserved: %v", result)
			}
			if got := await(t, joined); got != result {
				t.Fatalf("joined shutdown result: %v; want %v", got, result)
			}
			if got := p.Shutdown(ctx); got != result {
				t.Fatalf("repeated shutdown result: %v; want %v", got, result)
			}
			if failing.attempts.Load() != 1 {
				t.Fatal("engine shutdown was retried")
			}
			if p.Status() != scheduler.Closed {
				t.Fatal(p.Status())
			}
			if info := schedulerInfo(t, p); info != (scheduler.SchedulerInfo{Status: scheduler.Closed}) {
				t.Fatal(info)
			}
			if err := p.Start(); !errors.Is(err, scheduler.ErrClosed) {
				t.Fatal(err)
			}
			if err := p.Stop(ctx); !errors.Is(err, scheduler.ErrClosed) {
				t.Fatal(err)
			}
			if _, err := p.Add(scheduler.JobSpec{}, nil); !errors.Is(err, scheduler.ErrClosed) {
				t.Fatal(err)
			}
			if err := p.Remove(id); !errors.Is(err, scheduler.ErrClosed) {
				t.Fatal(err)
			}
			if _, err := p.Job(id); !errors.Is(err, scheduler.ErrClosed) {
				t.Fatal(err)
			}
			if _, err := p.Jobs(); !errors.Is(err, scheduler.ErrClosed) {
				t.Fatal(err)
			}
		})
	}
}
