package gocron

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	engine "github.com/go-co-op/gocron/v2"
	"github.com/gomnium/gomnium/registry"
	"github.com/gomnium/gomnium/scheduler"
	"github.com/jonboulle/clockwork"
)

var _ scheduler.Provider = (*provider)(nil)

// New creates a paused scheduler, defaulting to UTC. gocron creates an internal
// control goroutine; no job executes until Start. The caller must call Shutdown,
// including when Start is never called. No configuration sources are read.
func New(options Options) (scheduler.Provider, error) {
	p, err := newProvider(options, nil)
	if err != nil {
		return nil, err
	}
	return p, nil
}

// Clock injection stays private; production scheduling uses gocron's real clock.
func newProvider(options Options, clock clockwork.Clock) (*provider, error) {
	if options.MaxConcurrent < 0 {
		return nil, fmt.Errorf("%w: max_concurrent", registry.ErrInvalidOptions)
	}
	loaded, err := canonicalLocation(options.Location)
	if err != nil {
		return nil, err
	}
	if clock == nil {
		clock = clockwork.NewRealClock()
	}
	opts := []engine.SchedulerOption{engine.WithLocation(loaded), engine.WithClock(clock)}
	if options.MaxConcurrent > 0 {
		opts = append(opts, engine.WithLimitConcurrentJobs(uint(options.MaxConcurrent), engine.LimitModeReschedule))
	}
	e, err := engine.NewScheduler(opts...)
	if err != nil {
		return nil, providerError(err)
	}
	return &provider{mu: contextMutex{gate: make(chan struct{}, 1)}, engine: e, jobs: make(map[scheduler.JobID]*entry), clock: clock, handler: options.ErrorHandler, errorMessage: options.ErrorMessage}, nil
}

type provider struct {
	mu               contextMutex
	engine           engine.Scheduler
	jobs             map[scheduler.JobID]*entry
	state            scheduler.Status
	transition       *transition
	active           sync.WaitGroup
	clock            clockwork.Clock
	handler          func(scheduler.Failure)
	errorMessage     func(error) string
	activeExecutions uint64 // Includes admitted wrappers of removed jobs until exit.
	revision         uint64 // Lifecycle or membership changed; discard stale schedule reads.
}

type transition struct {
	done chan struct{}
	err  error // Published by closing done.
}

type entry struct {
	job       engine.Job
	info      scheduler.JobInfo // Protected by provider.mu, including after removal.
	completed time.Time         // Real monotonic task completion order, independent of hooks.
	succeeded time.Time
	failed    time.Time
}

func (p *provider) Status() scheduler.Status {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state
}

func (p *provider) Start() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.admission(); err != nil {
		return err
	}
	if p.state == scheduler.Running {
		return nil
	}
	p.engine.Start()
	p.state = scheduler.Running
	since := p.clock.Now().UTC()
	for _, e := range p.jobs {
		e.info.ScheduledSince = since
	}
	p.revision++
	return nil
}

func (p *provider) Stop(ctx context.Context) error { return p.stop(ctx, false) }

func (p *provider) Shutdown(ctx context.Context) error { return p.stop(ctx, true) }

func (p *provider) stop(ctx context.Context, permanent bool) error {
	if ctx == nil {
		return scheduler.ErrInvalidContext
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := p.mu.lockContext(ctx); err != nil {
		return err
	}
	// A ready gate and a cancelled context may both win the select. Check again
	// before committing a lifecycle change.
	if err := ctx.Err(); err != nil {
		p.mu.Unlock()
		return err
	}
	if !permanent && (p.state == scheduler.Closed || p.state == scheduler.ShuttingDown) {
		p.mu.Unlock()
		return scheduler.ErrClosed
	}
	if !permanent && p.state == scheduler.Stopped {
		p.mu.Unlock()
		return nil
	}
	t := p.transition
	if permanent && p.state != scheduler.Closed && p.state != scheduler.ShuttingDown {
		p.state = scheduler.ShuttingDown
		p.revision++
	}
	if t == nil {
		if !permanent {
			p.state = scheduler.Stopping
			p.revision++
		}
		t = &transition{done: make(chan struct{})}
		p.transition = t
		go p.drain(t)
	}
	p.mu.Unlock()
	select {
	case <-t.done:
		return t.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *provider) drain(t *transition) {
	// Keep a single owner of gocron's stop response channel. Caller deadlines
	// never abandon a transition, and Shutdown may promote an in-flight Stop.
	err := p.engine.StopJobsWithContext(context.Background())
	// gocron has its own finite stop timeout. Even if it expires, do not permit
	// restart until application callbacks (including removed jobs) have drained.
	p.active.Wait()
	p.mu.Lock()
	if p.state == scheduler.ShuttingDown {
		p.mu.Unlock()
		err = errors.Join(err, p.engine.ShutdownWithContext(context.Background()))
		p.mu.Lock()
		// Closed is terminal even if engine cleanup failed. Retain that failure
		// in the transition for all later Shutdown callers; never reuse the engine.
		p.engine = nil
		p.jobs = nil
		p.state = scheduler.Closed
	} else {
		// Drained callbacks do not establish that an errored engine stopped.
		// Keep admission/restart blocked; a later Stop retries quiescence, or
		// Shutdown permanently closes the instance. Never silently restart an
		// engine whose state is uncertain.
		if err == nil {
			p.state = scheduler.Stopped
		}
		p.transition = nil
	}
	t.err = providerError(err)
	close(t.done)
	p.mu.Unlock()
}

func (p *provider) admission() error {
	if p.state == scheduler.Closed || p.state == scheduler.ShuttingDown {
		return scheduler.ErrClosed
	}
	if p.state == scheduler.Stopping {
		return scheduler.ErrTransition
	}
	return nil
}

func (p *provider) Add(spec scheduler.JobSpec, task scheduler.Task) (scheduler.JobID, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.admission(); err != nil {
		return "", err
	}
	if task == nil {
		return "", scheduler.ErrInvalidJob
	}
	def, err := definition(spec.Schedule, p.clock.Now())
	if err != nil {
		return "", err
	}
	e := &entry{info: scheduler.JobInfo{Name: spec.Name, Tags: slices.Clone(spec.Tags), Schedule: spec.Schedule.Kind(), Singleton: spec.Singleton}}
	if interval, ok := spec.Schedule.(scheduler.IntervalSchedule); ok {
		e.info.Interval = interval.Every
	}
	if p.state == scheduler.Running {
		e.info.ScheduledSince = p.clock.Now().UTC()
	}
	opts := []engine.JobOption{engine.WithDaylightSavingsTimePolicy(engine.DaylightSavingsTimeSkip)}
	if spec.Name != "" {
		opts = append(opts, engine.WithName(spec.Name))
	}
	if len(spec.Tags) > 0 {
		opts = append(opts, engine.WithTags(slices.Clone(spec.Tags)...))
	}
	if spec.Singleton {
		opts = append(opts, engine.WithSingletonMode(engine.LimitModeReschedule))
	}
	job, err := p.engine.NewJob(def, engine.NewTask(func(ctx context.Context) error { return p.execute(ctx, e, task) }), opts...)
	if err != nil {
		// Setup has no side effects on registration failure. Omit raw cron text.
		return "", fmt.Errorf("%w: engine rejected schedule", scheduler.ErrInvalidSchedule)
	}
	e.job = job
	e.info.ID = scheduler.JobID(job.ID().String())
	p.jobs[e.info.ID] = e
	p.revision++
	return e.info.ID, nil
}

func (p *provider) Remove(id scheduler.JobID) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.admission(); err != nil {
		return err
	}
	e, ok := p.jobs[id]
	if !ok {
		return scheduler.ErrNotFound
	}
	if err := p.engine.RemoveJob(e.job.ID()); err != nil && !(e.info.Schedule == scheduler.OnceKind && errors.Is(err, engine.ErrJobNotFound)) {
		return providerError(err)
	}
	delete(p.jobs, id)
	p.revision++
	return nil
}

func (p *provider) Jobs() ([]scheduler.JobInfo, error) {
	p.mu.Lock()
	if p.state == scheduler.Closed {
		p.mu.Unlock()
		return nil, scheduler.ErrClosed
	}
	revision, queries := p.queries()
	p.mu.Unlock()
	readNextRuns(queries)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.state == scheduler.Closed {
		return nil, scheduler.ErrClosed
	}
	jobs := make([]scheduler.JobInfo, 0, len(p.jobs))
	now := p.clock.Now()
	for _, e := range p.jobs {
		info, err := p.snapshot(e, queries[e], revision, now)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, info)
	}
	slices.SortFunc(jobs, func(a, b scheduler.JobInfo) int { return strings.Compare(string(a.ID), string(b.ID)) })
	return jobs, nil
}

func (p *provider) Job(id scheduler.JobID) (scheduler.JobInfo, error) {
	p.mu.Lock()
	if p.state == scheduler.Closed {
		p.mu.Unlock()
		return scheduler.JobInfo{}, scheduler.ErrClosed
	}
	e, ok := p.jobs[id]
	if !ok {
		p.mu.Unlock()
		return scheduler.JobInfo{}, scheduler.ErrNotFound
	}
	revision, query := p.revision, p.query(e)
	p.mu.Unlock()
	query.read()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.state == scheduler.Closed {
		return scheduler.JobInfo{}, scheduler.ErrClosed
	}
	if p.jobs[id] != e {
		return scheduler.JobInfo{}, scheduler.ErrNotFound
	}
	return p.snapshot(e, query, revision, p.clock.Now())
}

// Info takes the final provider-owned snapshot after reading engine schedules
// without mu. Concurrent lifecycle/membership changes invalidate those reads.
func (p *provider) Info() (scheduler.SchedulerInfo, error) {
	p.mu.Lock()
	revision, queries := p.queries()
	p.mu.Unlock()
	readNextRuns(queries)
	p.mu.Lock()
	defer p.mu.Unlock()
	info := scheduler.SchedulerInfo{Status: p.state, TotalJobs: len(p.jobs), ActiveExecutions: p.activeExecutions}
	now := p.clock.Now()
	for _, e := range p.jobs {
		if e.info.Running > 0 {
			info.ActiveJobs++
		}
		next, err := p.nextRun(e, queries[e], revision, now)
		if err != nil {
			return scheduler.SchedulerInfo{}, err
		}
		if !next.IsZero() && (info.NextRun.IsZero() || next.Before(info.NextRun)) {
			info.NextRun = next
		}
	}
	return info, nil
}

// nextQuery owns only an immutable engine handle and one caller's observation.
// No application metadata or provider lock is held across its engine RPC.
type nextQuery struct {
	job  engine.Job
	next time.Time
	err  error
}

func (q *nextQuery) read() {
	if q != nil {
		q.next, q.err = q.job.NextRun()
	}
}
func readNextRuns(queries map[*entry]*nextQuery) {
	for _, q := range queries {
		q.read()
	}
}

// queries and query are called under mu; draining states never issue engine RPCs.
func (p *provider) queries() (uint64, map[*entry]*nextQuery) {
	if p.state != scheduler.Running {
		return p.revision, nil
	}
	queries := make(map[*entry]*nextQuery, len(p.jobs))
	for _, e := range p.jobs {
		if q := p.query(e); q != nil {
			queries[e] = q
		}
	}
	return p.revision, queries
}
func (p *provider) query(e *entry) *nextQuery {
	if p.state != scheduler.Running || (e.info.Schedule == scheduler.OnceKind && e.info.RunCount > 0) {
		return nil
	}
	return &nextQuery{job: e.job}
}
func (p *provider) snapshot(e *entry, q *nextQuery, revision uint64, now time.Time) (scheduler.JobInfo, error) {
	info := e.info
	info.Tags = slices.Clone(info.Tags)
	next, err := p.nextRun(e, q, revision, now)
	if err != nil {
		return scheduler.JobInfo{}, err
	}
	info.NextRun = next
	return info, nil
}
func (p *provider) nextRun(e *entry, q *nextQuery, revision uint64, now time.Time) (time.Time, error) {
	if p.state != scheduler.Running || p.revision != revision || q == nil || (e.info.Schedule == scheduler.OnceKind && e.info.RunCount > 0) {
		return time.Time{}, nil
	}
	if q.err != nil && !(e.info.Schedule == scheduler.OnceKind && errors.Is(q.err, engine.ErrJobNotFound)) {
		return time.Time{}, providerError(q.err)
	}
	// gocron may retain an elapsed occurrence for a busy singleton. Unknown is
	// preferable to a stale value, including when the query crossed a transition.
	if !q.next.After(now) {
		return time.Time{}, nil
	}
	return q.next, nil
}

func (p *provider) execute(parent context.Context, e *entry, task scheduler.Task) (err error) {
	p.mu.Lock()
	if p.state != scheduler.Running || p.jobs[e.info.ID] != e || (e.info.Schedule == scheduler.OnceKind && e.info.RunCount > 0) {
		p.mu.Unlock()
		return nil
	}
	p.active.Add(1)
	p.activeExecutions++
	e.info.RunCount++
	e.info.Running++
	e.info.LastStarted = p.clock.Now().UTC()
	p.mu.Unlock()
	ctx, cancel := context.WithCancel(parent)
	defer p.active.Done()
	defer cancel()
	// Keep drain accounting correct even if an application hook uses runtime.Goexit.
	defer func() {
		p.mu.Lock()
		e.info.Running--
		p.activeExecutions--
		p.mu.Unlock()
	}()
	started := time.Now() // Real monotonic time; neither fake schedule time nor queue delay.
	defer func() {
		panicked := recover() != nil
		contextErr := ctx.Err() // Observe cancellation at the callback completion boundary.
		finished := time.Now()
		completedAt := p.clock.Now().UTC()
		outcome := scheduler.OutcomeSuccess
		if panicked {
			err = scheduler.ErrPanic
			outcome = scheduler.OutcomeFailed
		} else if err != nil {
			outcome = scheduler.OutcomeFailed
			if cancellation(err, contextErr) {
				outcome = scheduler.OutcomeCancelled
			}
		}
		// Publish the result before calling application hooks. Completion order
		// uses real monotonic time, not formatter/observer return order.
		p.mu.Lock()
		if !finished.Before(e.completed) {
			e.completed = finished
			e.info.LastCompleted = completedAt
			e.info.LastOutcome = outcome
			e.info.LastDuration = finished.Sub(started)
		}
		switch outcome {
		case scheduler.OutcomeSuccess:
			if !finished.Before(e.succeeded) {
				e.succeeded = finished
				e.info.LastSucceededAt = completedAt
			}
		case scheduler.OutcomeFailed:
			e.info.FailureCount++
			if !finished.Before(e.failed) {
				e.failed = finished
			}
		case scheduler.OutcomeCancelled:
			e.info.CancellationCount++
		}
		p.mu.Unlock()
		if outcome == scheduler.OutcomeFailed {
			message := p.message(err) // Application code, never under mu.
			p.mu.Lock()
			// Only the latest failure may publish its prepared diagnostic. The
			// error/timestamp pair changes together and survives later success.
			if finished.Equal(e.failed) {
				e.info.LastError = message
				e.info.LastFailedAt = completedAt
			}
			p.mu.Unlock()
		}

		if err != nil {
			p.observe(scheduler.Failure{JobID: e.info.ID, Err: err}, outcome)
		}
	}()
	return task(ctx)
}

func (p *provider) observe(f scheduler.Failure, outcome scheduler.RunOutcome) {
	defer func() {
		if recover() != nil {
			slog.Error("scheduler error handler panicked", "job_id", f.JobID)
		}
	}()
	if p.handler != nil {
		p.handler(f)
	} else if outcome == scheduler.OutcomeCancelled {
		slog.Debug("scheduled task cancelled", "job_id", f.JobID)
	} else {
		slog.Error("scheduled task failed", "job_id", f.JobID, "panic", errors.Is(f.Err, scheduler.ErrPanic))
	}
}

func providerError(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%w: %w", scheduler.ErrProvider, err)
}

// contextMutex bounds lifecycle admission as well as draining. In particular,
// a caller deadline need not wait behind enumeration or registration holding mu.
// The gate is initialized once by the constructor and is never closed.
type contextMutex struct{ gate chan struct{} }

func (m *contextMutex) Lock()   { m.gate <- struct{}{} }
func (m *contextMutex) Unlock() { <-m.gate }
func (m *contextMutex) lockContext(ctx context.Context) error {
	select {
	case m.gate <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
