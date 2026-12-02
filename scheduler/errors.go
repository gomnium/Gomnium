package scheduler

import "errors"

var (
	ErrInvalidJob      = errors.New("scheduler: invalid job")
	ErrInvalidSchedule = errors.New("scheduler: invalid schedule")
	ErrInvalidProvider = errors.New("scheduler: nil provider")
	ErrInvalidContext  = errors.New("scheduler: nil context")
	ErrNotFound        = errors.New("scheduler: job not found")
	ErrClosed          = errors.New("scheduler: instance closed")
	ErrTransition      = errors.New("scheduler: stop in progress")
	ErrProvider        = errors.New("scheduler: provider failure")
	ErrPanic           = errors.New("scheduler: task panicked")
)
