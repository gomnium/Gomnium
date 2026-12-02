package gocron

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	engine "github.com/go-co-op/gocron/v2"
	"github.com/gomnium/gomnium/scheduler"
)

type heldNextRun struct {
	engine.Job
	entered chan struct{}
	release chan struct{}
	next    time.Time
	err     error
}

func (j heldNextRun) NextRun() (time.Time, error) {
	j.entered <- struct{}{}
	<-j.release
	return j.next, j.err
}

func TestSlowMonitoringDoesNotHoldProviderLock(t *testing.T) {
	for _, method := range []string{"info", "job", "jobs"} {
		t.Run(method, func(t *testing.T) {
			p, _ := makeProvider(t, Options{}, time.Now())
			enteredTask, releaseTask := make(chan struct{}), make(chan struct{})
			defer close(releaseTask)
			id, err := p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(time.Hour)}, func(context.Context) error {
				close(enteredTask)
				<-releaseTask
				return errors.New("record while monitoring is slow")
			})
			must(t, err)
			must(t, p.Start())
			trigger(t, p, id)
			await(t, enteredTask)
			held := heldNextRun{Job: p.jobs[id].job, entered: make(chan struct{}, 1), release: make(chan struct{}), next: time.Now().Add(time.Hour)}
			defer close(held.release)
			p.mu.Lock()
			p.jobs[id].job = held
			p.mu.Unlock()
			finished := make(chan error, 1)
			go func() {
				switch method {
				case "info":
					_, err := p.Info()
					finished <- err
				case "job":
					_, err := p.Job(id)
					finished <- err
				default:
					_, err := p.Jobs()
					finished <- err
				}
			}()
			await(t, held.entered)
			// The engine read remains blocked while registration, bookkeeping and Stop
			// all complete. No wall-clock speed threshold is needed for this regression.
			registration := make(chan error, 1)
			go func() {
				added, err := p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(time.Hour)}, func(context.Context) error { return nil })
				if err == nil {
					err = p.Remove(added)
				}
				registration <- err
			}()
			must(t, await(t, registration))
			releaseTask <- struct{}{}
			stopped := make(chan error, 1)
			go func() { stopped <- p.Stop(context.Background()) }()
			must(t, await(t, stopped))
			current := jobInfo(t, p, id)
			if current.Running != 0 || current.FailureCount != 1 || current.LastOutcome != scheduler.OutcomeFailed {
				t.Fatal(current)
			}
			held.release <- struct{}{}
			must(t, await(t, finished))
		})
	}
}

func TestMonitoringInvalidatesCrossedTransitions(t *testing.T) {
	for _, change := range []string{"restart", "membership", "remove", "shutdown"} {
		for _, method := range []string{"info", "job", "jobs"} {
			t.Run(change+"/"+method, func(t *testing.T) {
				p, _ := makeProvider(t, Options{}, time.Now())
				id, err := p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(time.Hour)}, func(context.Context) error { return nil })
				must(t, err)
				must(t, p.Start())
				held := heldNextRun{Job: p.jobs[id].job, entered: make(chan struct{}, 1), release: make(chan struct{}), next: time.Now().Add(time.Hour), err: errors.New("stale engine observation")}
				defer close(held.release)
				p.mu.Lock()
				p.jobs[id].job = held
				p.mu.Unlock()
				type result struct {
					info scheduler.SchedulerInfo
					job  scheduler.JobInfo
					jobs []scheduler.JobInfo
					err  error
				}
				finished := make(chan result, 1)
				go func() {
					var r result
					switch method {
					case "info":
						r.info, r.err = p.Info()
					case "job":
						r.job, r.err = p.Job(id)
					default:
						r.jobs, r.err = p.Jobs()
					}
					finished <- r
				}()
				await(t, held.entered)
				changed := make(chan error, 1)
				go func() {
					var err error
					switch change {
					case "restart":
						err = p.Stop(context.Background())
						if err == nil {
							err = p.Start()
						}
					case "membership":
						_, err = p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(2 * time.Hour)}, func(context.Context) error { return nil })
					case "remove":
						err = p.Remove(id)
					case "shutdown":
						err = p.Shutdown(context.Background())
					}
					changed <- err
				}()
				must(t, await(t, changed))
				held.release <- struct{}{}
				r := await(t, finished)
				if change == "shutdown" && method != "info" {
					if !errors.Is(r.err, scheduler.ErrClosed) {
						t.Fatal(r.err)
					}
					return
				}
				if change == "remove" && method == "job" {
					if !errors.Is(r.err, scheduler.ErrNotFound) {
						t.Fatal(r.err)
					}
					return
				}
				must(t, r.err)
				if method == "info" {
					if !r.info.NextRun.IsZero() {
						t.Fatal(r.info)
					}
					expected := 1
					if change == "membership" {
						expected = 2
					}
					if change == "remove" || change == "shutdown" {
						expected = 0
					}
					if r.info.TotalJobs != expected {
						t.Fatal(r.info)
					}
					if change == "shutdown" && r.info.Status != scheduler.Closed {
						t.Fatal(r.info)
					}
				} else if method == "job" {
					if !r.job.NextRun.IsZero() {
						t.Fatal(r.job)
					}
				} else {
					for _, job := range r.jobs {
						if !job.NextRun.IsZero() {
							t.Fatal(job)
						}
					}
				}
			})
		}
	}
}

func TestConcurrentMonitoringAndLifecycleChanges(t *testing.T) {
	p, _ := makeProvider(t, Options{}, time.Now())
	must(t, p.Start())
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Go(func() {
			for j := 0; j < 25; j++ {
				_, err := p.Info()
				if err != nil && !errors.Is(err, scheduler.ErrClosed) {
					t.Error(err)
				}
				_, err = p.Jobs()
				if err != nil && !errors.Is(err, scheduler.ErrClosed) {
					t.Error(err)
				}
			}
		})
	}
	for i := 0; i < 3; i++ {
		wg.Go(func() {
			for j := 0; j < 10; j++ {
				must(t, p.Stop(context.Background()))
				err := p.Start()
				if err != nil && !errors.Is(err, scheduler.ErrTransition) {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	must(t, p.Shutdown(context.Background()))
}
