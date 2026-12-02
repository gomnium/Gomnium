package server

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
	"time"
)

// acceptingListener gates the first successful Accept until startup commits.
// Deadline-capable listeners can validate acceptance without external traffic:
// an expired accept deadline is a bounded capability probe, never a sleep. Other
// listeners must produce one real connection. Merely entering Accept proves no
// synchronous success for an opaque implementation.
type acceptingListener struct {
	net.Listener
	ready     chan struct{}
	commit    chan struct{}
	closed    chan struct{}
	closeOnce sync.Once
	closeErr  error
	confirmed bool // accessed only by the Serve accept goroutine
}

func newAcceptingListener(l net.Listener) *acceptingListener {
	return &acceptingListener{Listener: l, ready: make(chan struct{}), commit: make(chan struct{}), closed: make(chan struct{})}
}

func (l *acceptingListener) Accept() (net.Conn, error) {
	if l.confirmed {
		return l.Listener.Accept()
	}
	var c net.Conn
	var err error
	if d, ok := l.Listener.(interface{ SetDeadline(time.Time) error }); ok {
		if err = d.SetDeadline(time.Now()); err != nil {
			return nil, err
		}
		c, err = l.Listener.Accept()
		resetErr := d.SetDeadline(time.Time{})
		if resetErr != nil {
			if c != nil {
				_ = c.Close()
			}
			return nil, errors.Join(err, resetErr)
		}
		var timeout net.Error
		if errors.As(err, &timeout) && timeout.Timeout() {
			err = nil
		}
	} else {
		c, err = l.Listener.Accept()
	}
	if err != nil {
		return c, err
	}
	l.confirmed = true
	close(l.ready)
	select {
	case <-l.commit:
		select {
		case <-l.closed:
			if c != nil {
				_ = c.Close()
			}
			return nil, net.ErrClosed
		default:
		}
		if c != nil {
			return c, nil
		}
		return l.Listener.Accept()
	case <-l.closed:
		if c != nil {
			_ = c.Close()
		}
		return nil, net.ErrClosed
	}
}

func (l *acceptingListener) Close() error {
	l.closeOnce.Do(func() { close(l.closed); l.closeErr = l.Listener.Close() })
	return l.closeErr
}

func (s *Server) serve(l *acceptingListener) {
	err := s.http.Serve(l)
	s.mu.Lock()
	starting := s.state == Starting
	if errors.Is(err, http.ErrServerClosed) && s.shutdownRequested {
		err = nil
	}
	s.serveAlive = false
	s.serveErr = failure("HTTP serving", err)
	if s.state == Starting || s.state == Running {
		s.state = Failed
	}
	close(s.serveDone)
	s.mu.Unlock()
	// Start owns rollback while holding the lifecycle gate. Once Start releases
	// it, unexpected runtime failure must also clean up Start-only applications.
	if err != nil && !starting {
		ctx, cancel := context.WithTimeout(context.Background(), s.c.Server.ShutdownTimeout)
		defer cancel()
		_ = s.Shutdown(ctx)
	}
}

func (s *Server) startServing(ctx context.Context, listener net.Listener) error {
	l := newAcceptingListener(listener)
	s.mu.Lock()
	s.listener = listener
	s.address = listener.Addr().String()
	s.serveStarted = true
	s.serveAlive = true
	s.mu.Unlock()
	go s.serve(l)
	select {
	case <-s.serveDone:
		s.mu.RLock()
		err := s.serveErr
		s.mu.RUnlock()
		if err == nil {
			return context.Canceled
		}
		return err
	case <-ctx.Done():
		s.mu.RLock()
		err := s.serveErr
		s.mu.RUnlock()
		if err != nil {
			return err
		}
		return ctx.Err()
	case <-l.ready:
	}
	s.mu.Lock()
	if !s.serveAlive {
		err := s.serveErr
		s.mu.Unlock()
		if err == nil {
			return context.Canceled
		}
		return err
	}
	if s.shutdownRequested || ctx.Err() != nil {
		s.mu.Unlock()
		return context.Canceled
	}
	s.state = Running
	close(l.commit)
	s.mu.Unlock()
	return nil
}

func (s *Server) drainHTTP(ctx context.Context) error {
	if s.http == nil {
		return nil
	}
	err := failure("HTTP drain", s.http.Shutdown(ctx))
	if err != nil {
		err = errors.Join(err, failure("HTTP force close", s.http.Close()))
	}
	if s.serveStarted {
		select {
		case <-s.serveDone:
		case <-ctx.Done():
			return errors.Join(err, ctx.Err())
		}
	}
	return err
}
