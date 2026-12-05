package server

import (
	"context"
	"errors"

	"github.com/gomnium/gomnium/scheduler"
)

// RegisterJob attaches a job between Init and Start. Shutdown removes the job
// from a borrowed scheduler and leaves other applications' jobs alone.
func (s *Server) RegisterJob(spec scheduler.JobSpec, task scheduler.Task) (scheduler.JobID, error) {
	if err := s.acquire(context.Background(), false); err != nil {
		return "", err
	}
	defer s.release()
	if s.State() != Initialized {
		return "", ErrState
	}
	worker, err := s.Scheduler()
	if err != nil {
		return "", err
	}
	id, err := worker.Add(spec, task)
	if err != nil {
		return "", err
	}
	if !nilValue(s.o.Scheduler) && !s.o.OwnScheduler {
		s.cleanup = append(s.cleanup, func(context.Context) error {
			err := worker.Remove(id)
			if errors.Is(err, scheduler.ErrNotFound) || errors.Is(err, scheduler.ErrClosed) {
				return nil
			}
			return err
		})
	}
	return id, nil
}
