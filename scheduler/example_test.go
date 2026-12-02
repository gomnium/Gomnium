package scheduler_test

import (
	"context"
	"fmt"
	"time"

	"github.com/gomnium/gomnium/scheduler"
	"github.com/gomnium/gomnium/scheduler/gocron"
)

func ExampleNew() {
	s, err := scheduler.New(gocron.Name, gocron.Options{Location: time.UTC})
	if err != nil {
		panic(err)
	}
	defer func() {
		if err := s.Shutdown(context.Background()); err != nil {
			panic(err)
		}
	}()
	id, err := s.Add(scheduler.JobSpec{Name: "cleanup", Schedule: scheduler.Interval(5 * time.Minute), Tags: []string{"maintenance"}, Singleton: true}, func(ctx context.Context) error {
		// Capture application dependencies in this closure and respect ctx.Done().
		return ctx.Err()
	})
	if err != nil {
		panic(err)
	}
	if err := s.Start(); err != nil {
		panic(err)
	}
	info, err := s.Job(id)
	if err != nil {
		panic(err)
	}
	fmt.Println(info.Name, info.Singleton)
	// Output: cleanup true
}

func ExampleWeeklyAt() {
	schedule := scheduler.WeeklyAt(scheduler.TimeOfDay{Hour: 8}, time.Monday, time.Friday)
	fmt.Println(schedule.Kind() == scheduler.WeeklyKind)
	// Output: true
}

func ExampleProvider_Info() {
	s, err := scheduler.New(gocron.Name, gocron.Options{})
	if err != nil {
		panic(err)
	}
	defer func() {
		if err := s.Shutdown(context.Background()); err != nil {
			panic(err)
		}
	}()
	id, err := s.Add(scheduler.JobSpec{Name: "cleanup", Schedule: scheduler.Interval(5 * time.Minute)}, func(context.Context) error { return nil })
	if err != nil {
		panic(err)
	}
	if err := s.Start(); err != nil {
		panic(err)
	}
	info, err := s.Info()
	if err != nil {
		panic(err)
	}
	fmt.Println("Scheduler status:", info.Status)
	fmt.Println("Total jobs:", info.TotalJobs)
	fmt.Println("Active jobs:", info.ActiveJobs)
	fmt.Println("Active executions:", info.ActiveExecutions)
	fmt.Println("Next execution known:", !info.NextRun.IsZero())
	fmt.Println("Idle:", info.Status == scheduler.Running && info.ActiveExecutions == 0)
	job, err := s.Job(id)
	if err != nil {
		panic(err)
	}
	// Failed outcome/counters can be visible before ErrorMessage finishes.
	// LastError/LastFailedAt may still describe the previous prepared failure;
	// an empty LastError alone does not mean the task has never failed.
	fmt.Printf("%s: outcome=%s, failures=%d, cancellations=%d, last error=%q, duration=%s\n", job.Name, job.LastOutcome, job.FailureCount, job.CancellationCount, job.LastError, job.LastDuration)
	// Output:
	// Scheduler status: running
	// Total jobs: 1
	// Active jobs: 0
	// Active executions: 0
	// Next execution known: true
	// Idle: true
	// cleanup: outcome=unknown, failures=0, cancellations=0, last error="", duration=0s
}
