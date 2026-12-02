package gocron

import (
	"context"
	"testing"
	"time"

	engine "github.com/go-co-op/gocron/v2"
	"github.com/gomnium/gomnium/scheduler"
)

type delayedNextRun struct {
	engine.Job
	delay time.Duration
}

func (j delayedNextRun) NextRun() (time.Time, error) { time.Sleep(j.delay); return j.Job.NextRun() }

// Compare unrelated registration while a monitoring reader repeatedly asks for
// an engine timestamp. The injected delay models a slow query, not task work.
func BenchmarkMonitoringContention(b *testing.B) {
	for _, delay := range []time.Duration{0, time.Millisecond} {
		b.Run(delay.String(), func(b *testing.B) {
			p, err := newProvider(Options{}, nil)
			if err != nil {
				b.Fatal(err)
			}
			defer func() {
				if err := p.Shutdown(context.Background()); err != nil {
					b.Error(err)
				}
			}()
			id, err := p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(time.Hour)}, func(context.Context) error { return nil })
			if err != nil {
				b.Fatal(err)
			}
			p.jobs[id].job = delayedNextRun{Job: p.jobs[id].job, delay: delay}
			if err := p.Start(); err != nil {
				b.Fatal(err)
			}
			stop, done := make(chan struct{}), make(chan struct{})
			go func() {
				defer close(done)
				for {
					select {
					case <-stop:
						return
					default:
					}
					if _, err := p.Info(); err != nil {
						b.Error(err)
						return
					}
				}
			}()
			defer func() { close(stop); <-done }()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				added, err := p.Add(scheduler.JobSpec{Schedule: scheduler.Interval(time.Hour)}, func(context.Context) error { return nil })
				if err != nil {
					b.Fatal(err)
				}
				if err := p.Remove(added); err != nil {
					b.Fatal(err)
				}
			}
			b.StopTimer()

		})
	}
}
