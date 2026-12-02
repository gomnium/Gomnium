package scheduler

import "time"

// JobID is an opaque identity, stable until removal within one provider instance.
// It is not a durable identity across application restarts.
type JobID string

// JobSpec independently defines a job. Names need not be unique. Tags and names
// are case sensitive. Singleton skips overlapping occurrences of this job within
// this scheduler instance; false permits overlap. Providers snapshot slices.
type JobSpec struct {
	Name      string
	Schedule  Schedule
	Tags      []string
	Singleton bool
}

// JobInfo is an owned in-memory metadata snapshot. RunCount counts admitted
// tasks. FailureCount counts application errors and recovered panics exactly once;
// CancellationCount separately counts cooperative cancellation reported by a task.
// A nil return is success even when cancellation was signalled. A cancellation
// error is cancelled only when it matches the execution context's non-nil Err;
// other errors remain failures. Mixed application/cancellation errors are failures.
//
// Running includes task execution, message preparation and failure observation,
// preserving the lifecycle's drain accounting. LastStarted records the latest
// start. LastCompleted, LastOutcome and LastDuration belong to the latest task
// completion, independently of observer/formatter completion order. LastDuration
// measures the callback alone with a monotonic clock, excluding scheduling delay
// and hooks. Unknown/zero means no task completion has been observed.
//
// LastError is the most recent failed task's bounded, prepared UTF-8 diagnostic;
// LastFailedAt records that task's completion. Success/cancellation/start never
// clear failure history. An explicit formatter may suppress the message entirely.
// Default application error text can contain secrets: return safe errors or
// configure provider redaction. Panic payloads must never be stored by default.
//
// NextRun is zero before Start, while paused/draining, or when a future occurrence
// cannot be reported (including engine bookkeeping for a busy singleton, or
// lifecycle/membership changes concurrent with an engine observation).
// Enumeration is not a transaction across engine job schedules.
type JobInfo struct {
	ID        JobID
	Name      string
	Tags      []string
	Schedule  ScheduleKind
	Singleton bool
	// ScheduledSince is when this job was registered on a running provider or last resumed.
	ScheduledSince time.Time
	// Interval is the configured period for interval jobs; zero for calendar schedules.
	Interval time.Duration
	// LastSucceededAt is retained across failed and cancelled completions.
	LastSucceededAt   time.Time
	LastStarted       time.Time
	LastCompleted     time.Time
	NextRun           time.Time
	Running           uint64
	RunCount          uint64
	FailureCount      uint64
	CancellationCount uint64
	LastOutcome       RunOutcome
	LastError         string
	LastFailedAt      time.Time
	LastDuration      time.Duration
}

// SchedulerInfo separates lifecycle from execution activity. A Running instance
// with ActiveExecutions == 0 is idle. TotalJobs includes completed/missed one-time
// definitions until removal; ActiveJobs counts distinct registered jobs with
// Running > 0. ActiveExecutions also counts executions of removed jobs still
// draining, and includes message preparation/observation just like JobInfo.Running.
// NextRun is the earliest reliable future time observed among registered jobs;
// zero means unavailable, including outside Running. Provider-owned fields form
// a coherent snapshot; engine schedule observations are not a global transaction.
// Info remains usable after Closed, when all counts and NextRun are zero.
type SchedulerInfo struct {
	Status           Status
	TotalJobs        int
	ActiveJobs       int
	ActiveExecutions uint64
	NextRun          time.Time
}

// Failure describes any non-nil task result, including cooperative cancellation,
// or a recovered panic. This preserves the existing observer notification contract.
// Panic values are
// deliberately omitted; Err is ErrPanic in that case. Returned task errors retain
// their identity. Handlers must be concurrency safe and return promptly. They run
// on the execution goroutine; inspection is allowed, waiting for shutdown is not.
type Failure struct {
	JobID JobID
	Err   error
}
