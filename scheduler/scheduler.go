// Package scheduler provides independent, in-process job schedulers through
// registered provider factories. Applications own each provider's Shutdown.
package scheduler

import (
	"context"
	"reflect"

	"github.com/gomnium/gomnium/registry"
)

// Status is a scheduler lifecycle state.
type Status uint8

const (
	Created      Status = iota // Constructed; jobs do not execute.
	Running                    // Accepting scheduled executions.
	Stopping                   // Pausing/draining or awaiting stop confirmation; no restart.
	Stopped                    // Paused; definitions retained and Start is allowed.
	Closed                     // Permanently unusable; callbacks drained and engine shutdown returned, possibly with error.
	ShuttingDown               // Permanent shutdown is draining; existing values are preserved.
)

// String returns a stable lifecycle name, or "unknown" for an invalid value.
func (s Status) String() string {
	switch s {
	case Created:
		return "created"
	case Running:
		return "running"
	case Stopping:
		return "stopping"
	case Stopped:
		return "stopped"
	case ShuttingDown:
		return "shutting_down"
	case Closed:
		return "closed"
	default:
		return "unknown"
	}
}

// Task receives a fresh, cancellable context for each execution. Cancellation is
// cooperative. Capture arguments in a closure; no argument reflection is needed.
type Task func(context.Context) error

// Provider is the concurrency-safe Scheduler contract. Start is nonblocking and
// idempotent while Running. Stop is idempotent while Stopped; stopping Created
// moves it to Stopped on success. An underlying engine stop error must block
// restart until the provider confirms it stopped; gocron retains Stopping and allows
// a later Stop to retry. Start/Add/Remove during Stopping return ErrTransition.
// Stop cancels running tasks and retains definitions. Shutdown permanently closes
// admission, cancels tasks and attempts resource cleanup; it is idempotent and cannot
// be reversed. Start/Add/Remove/Stop return ErrClosed once ShuttingDown begins.
// Closed follows callback drain and return of the engine shutdown call, even on
// error; it means permanently unusable, not necessarily successful cleanup.
// Engine stop/shutdown errors are wrapped with ErrProvider. Repeated Shutdown
// calls wait on the same transition and retain its result without retrying cleanup.
//
// Stop/Shutdown contexts bound the caller's wait, not callback lifetime. Once
// initiated, cancellation and draining continue after a deadline; a later call
// can wait again. Already-cancelled contexts cause no state change. Nil contexts
// return ErrInvalidContext. Tasks, formatters and observers must not synchronously
// wait for their own scheduler to stop or shut down.
//
// Add rejects nil tasks and invalid schedules synchronously, leaving no partial
// job. Remove prevents future callback admission and cancels running executions
// of that job without waiting. Missing IDs return ErrNotFound. Jobs returns owned
// snapshots sorted by ID (empty results are non-nil); Job inspects one ID.
// Inspection remains available during Stopping and ShuttingDown, with zero NextRun.
// After Closed, job operations and Start return ErrClosed before validation.
// Info remains available in every state, including Closed; provider-owned counts
// are coherent, while engine next-run observations need not be atomic. If
// lifecycle or job membership changes during a read, NextRun may be unknown.
type Provider interface {
	Start() error
	Stop(context.Context) error
	Shutdown(context.Context) error
	Add(JobSpec, Task) (JobID, error)
	Remove(JobID) error
	Jobs() ([]JobInfo, error)
	Job(JobID) (JobInfo, error)
	Status() Status
	Info() (SchedulerInfo, error)
}

var providers registry.Registry[Provider]

// Register stores a typed factory and optional dynamic decoder without creating
// a provider. Names and errors follow Registry's contract.
func Register[O any](name string, factory func(O) (Provider, error), decode func(map[string]any) (O, error)) error {
	return registry.Register(&providers, name, factory, decode)
}

// MustRegister is Register for initialization; it panics on registration errors.
func MustRegister[O any](name string, factory func(O) (Provider, error), decode func(map[string]any) (O, error)) {
	registry.MustRegister(&providers, name, factory, decode)
}

// Providers returns sorted canonical names of registered factories.
func Providers() []string { return providers.Names() }

// New constructs an independent provider, without starting scheduled execution.
// Import its provider package first. Untyped nil options are rejected by Registry.
// The caller owns Shutdown. No shared default or singleton scheduler exists.
func New(name string, options any) (Provider, error) {
	p, err := providers.Create(name, options)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, ErrInvalidProvider
	}
	v := reflect.ValueOf(p)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		if v.IsNil() {
			return nil, ErrInvalidProvider
		}
	}
	return p, nil
}
