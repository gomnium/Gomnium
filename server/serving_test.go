package server

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gomnium/gomnium/cache"
	"github.com/gomnium/gomnium/cache/memory"
	"github.com/gomnium/gomnium/scheduler"
)

type acceptOutcome struct {
	conn net.Conn
	err  error
}
type controlledListener struct {
	entered  chan struct{}
	exited   chan struct{}
	outcomes chan acceptOutcome
	closed   chan struct{}
	once     sync.Once
}

func newControlledListener() *controlledListener {
	return &controlledListener{entered: make(chan struct{}, 8), exited: make(chan struct{}, 8), outcomes: make(chan acceptOutcome), closed: make(chan struct{})}
}
func (l *controlledListener) Accept() (net.Conn, error) {
	l.entered <- struct{}{}
	defer func() { l.exited <- struct{}{} }()
	select {
	case o := <-l.outcomes:
		return o.conn, o.err
	case <-l.closed:
		return nil, net.ErrClosed
	}
}
func (l *controlledListener) Close() error { l.once.Do(func() { close(l.closed) }); return nil }
func (*controlledListener) Addr() net.Addr {
	return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 4567}
}

type immediateListener struct {
	*controlledListener
	err error
}

func (l *immediateListener) Accept() (net.Conn, error) { return nil, l.err }

func TestImmediatelyFailingListenerRollsBack(t *testing.T) {
	for _, closed := range []bool{false, true} {
		t.Run(fmt.Sprint(closed), func(t *testing.T) {
			original := errors.New("private accept failure")
			var listener net.Listener = &immediateListener{newControlledListener(), original}
			if closed {
				native, err := net.Listen("tcp", "127.0.0.1:0")
				must(t, err)
				must(t, native.Close())
				listener = native
				original = net.ErrClosed
			}
			owned, err := cache.New("memory", memory.Options{GCInterval: -1})
			must(t, err)
			borrowed, err := cache.New("memory", memory.Options{GCInterval: -1})
			must(t, err)
			defer borrowed.Close()
			var banner bytes.Buffer
			var stopCount atomic.Int32
			workerDone := make(chan struct{})
			var cancel context.CancelFunc
			c := testConfig()
			c.Server.Banner.Enabled = true
			c.Scheduler.Enabled = true
			s := newApp(t, Options{Config: c, Listener: listener, Output: &banner, Caches: map[string]CacheResource{"owned": {Cache: owned, Owned: true}, "borrowed": {Cache: borrowed}}, Components: []Component{{Name: "mailer worker", Start: func(context.Context) error {
				ctx, stop := context.WithCancel(context.Background())
				cancel = stop
				go func() { defer close(workerDone); <-ctx.Done() }()
				return nil
			}, Stop: func(context.Context) error {
				stopCount.Add(1)
				if cancel != nil {
					cancel()
					<-workerDone
				}
				return nil
			}}}})
			must(t, s.Init(t.Context()))
			p, err := s.Scheduler()
			must(t, err)
			err = s.Start(t.Context())
			if !errors.Is(err, original) {
				t.Fatal("underlying serving error lost", err)
			}
			if banner.Len() != 0 || s.Ready(t.Context()) {
				t.Fatal("failed startup reported ready", banner.String())
			}
			if _, err = owned.Stats(); !errors.Is(err, cache.ErrClosed) {
				t.Fatal("owned cache stayed open", err)
			}
			_, err = borrowed.Stats()
			must(t, err)
			if p.Status() != scheduler.Closed || stopCount.Load() != 1 {
				t.Fatal("background work was not stopped", p.Status(), stopCount.Load())
			}
			<-workerDone
			<-s.serveDone
			if err = s.Shutdown(t.Context()); !errors.Is(err, original) {
				t.Fatal(err)
			}
			if err = s.Shutdown(t.Context()); !errors.Is(err, original) {
				t.Fatal(err)
			}
			if s.State() != Stopped || stopCount.Load() != 1 {
				t.Fatal(s.State(), stopCount.Load())
			}
		})
	}
}

func TestOpaqueAcceptHandshakeAndRuntimeFailure(t *testing.T) {
	l := newControlledListener()
	var stops atomic.Int32
	s := newApp(t, Options{Listener: l, Components: []Component{{Name: "service", Stop: func(context.Context) error { stops.Add(1); return nil }}}})
	must(t, s.Init(t.Context()))
	must(t, s.Router().GET("/hello", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "hello") })))
	started := make(chan error, 1)
	go func() { started <- s.Start(context.Background()) }()
	<-l.entered
	if s.Ready(t.Context()) || s.State() != Starting {
		t.Fatal("Accept entry is not operational readiness")
	}
	select {
	case err := <-started:
		t.Fatal("opaque listener reported success without a connection", err)
	default:
	}
	serverConn, clientConn := net.Pipe()
	defer clientConn.Close()
	l.outcomes <- acceptOutcome{conn: serverConn}
	must(t, <-started)
	requestDone := make(chan error, 1)
	go func() {
		_, err := io.WriteString(clientConn, "GET /hello HTTP/1.1\r\nHost: example\r\nConnection: close\r\n\r\n")
		requestDone <- err
	}()
	response, err := http.ReadResponse(bufio.NewReader(clientConn), nil)
	must(t, err)
	body, err := io.ReadAll(response.Body)
	must(t, err)
	response.Body.Close()
	must(t, <-requestDone)
	if string(body) != "hello" || !s.Ready(t.Context()) {
		t.Fatal(response.StatusCode, string(body))
	}
	<-l.entered
	original := errors.New("later listener failure")
	l.outcomes <- acceptOutcome{err: original}
	<-s.serveDone
	if s.Ready(t.Context()) {
		t.Fatal("readiness survived serving termination")
	}
	if err = s.Shutdown(t.Context()); !errors.Is(err, original) {
		t.Fatal(err)
	}
	if stops.Load() != 1 || s.State() != Stopped {
		t.Fatal(stops.Load(), s.State())
	}
	select {
	case <-l.closed:
	default:
		t.Fatal("transferred listener not closed")
	}
}

func TestRunPropagatesListenerFailureAfterReady(t *testing.T) {
	l := newControlledListener()
	w := &notifyingWriter{written: make(chan struct{})}
	c := testConfig()
	c.Server.Banner.Enabled = true
	s := newApp(t, Options{Config: c, Listener: l, Output: w})
	done := make(chan error, 1)
	go func() { done <- s.Run(context.Background()) }()
	<-l.entered
	a, b := net.Pipe()
	l.outcomes <- acceptOutcome{conn: a}
	<-w.written
	if !strings.Contains(w.text, "Application ready") {
		t.Fatal(w.text)
	}
	_ = b.Close()
	<-l.entered
	original := errors.New("runtime accept failure")
	l.outcomes <- acceptOutcome{err: original}
	if err := <-done; !errors.Is(err, original) {
		t.Fatal(err)
	}
	if s.Ready(t.Context()) || s.State() != Stopped {
		t.Fatal(s.State())
	}
}

type notifyingWriter struct {
	written chan struct{}
	text    string
}

func (w *notifyingWriter) Write(p []byte) (int, error) {
	w.text = string(p)
	close(w.written)
	return len(p), nil
}

func TestConcurrentStartRunShutdownDuringAccept(t *testing.T) {
	l := newControlledListener()
	var stops atomic.Int32
	s := newApp(t, Options{Listener: l, Components: []Component{{Name: "service", Stop: func(context.Context) error { stops.Add(1); return nil }}}})
	must(t, s.Init(t.Context()))
	startDone := make(chan error, 1)
	go func() { startDone <- s.Start(context.Background()) }()
	<-l.entered
	if err := s.Start(t.Context()); !errors.Is(err, ErrState) {
		t.Fatal(err)
	}
	if err := s.Run(t.Context()); !errors.Is(err, ErrState) {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { must(t, s.Shutdown(context.Background())) })
	}
	if err := <-startDone; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	wg.Wait()
	<-l.exited
	<-s.serveDone
	if stops.Load() != 1 || s.Ready(t.Context()) || s.State() != Stopped {
		t.Fatal(stops.Load(), s.State())
	}
}

func TestStandardListenerHandshakeNeedsNoRequest(t *testing.T) {
	s := newApp(t, Options{})
	must(t, s.Init(t.Context()))
	must(t, s.Start(t.Context()))
	if !s.Ready(t.Context()) {
		t.Fatal("standard listener required external traffic")
	}
	if code, _, _ := request(t, s, "GET", "/health/ready"); code != 200 {
		t.Fatal(code)
	}
	must(t, s.Shutdown(t.Context()))
	must(t, s.Shutdown(t.Context()))
	<-s.serveDone
}

func TestOwnedNativeListenerRuntimeFailure(t *testing.T) {
	c := testConfig()
	c.Cache = CacheConfig{Default: "main", Providers: map[string]ProviderConfig{"main": {Provider: "memory", Options: map[string]any{"gc_interval": "-1s"}}}}
	s := newApp(t, Options{Config: c})
	must(t, s.Init(t.Context()))
	m, err := s.Cache("")
	must(t, err)
	must(t, s.Start(t.Context()))
	must(t, s.listener.Close())
	<-s.serveDone
	if s.Ready(t.Context()) {
		t.Fatal("closed native listener ready")
	}
	if err = s.Shutdown(t.Context()); !errors.Is(err, net.ErrClosed) {
		t.Fatal(err)
	}
	if _, err = m.Stats(); !errors.Is(err, cache.ErrClosed) {
		t.Fatal("owned resource not released", err)
	}
}

func TestOpaqueStartupCancellationUnblocksAccept(t *testing.T) {
	l := newControlledListener()
	s := newApp(t, Options{Listener: l})
	must(t, s.Init(t.Context()))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Start(ctx) }()
	<-l.entered
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	<-l.exited
	<-s.serveDone
	if s.Ready(t.Context()) {
		t.Fatal("cancelled handshake ready")
	}
	must(t, s.Shutdown(t.Context()))
}

type probeErrorListener struct {
	*controlledListener
	conn                net.Conn
	acceptErr, resetErr error
}

func (l *probeErrorListener) Accept() (net.Conn, error) { return l.conn, l.acceptErr }
func (l *probeErrorListener) SetDeadline(deadline time.Time) error {
	if deadline.IsZero() {
		return l.resetErr
	}
	return nil
}

func TestHandshakeProbeErrorsPreserveCause(t *testing.T) {
	original := errors.New("private probe failure")
	for _, reset := range []bool{false, true} {
		l := &probeErrorListener{controlledListener: newControlledListener(), acceptErr: original}
		var peer net.Conn
		if reset {
			l.conn, peer = net.Pipe()
			defer peer.Close()
			l.acceptErr = nil
			l.resetErr = original
		}
		s := newApp(t, Options{Listener: l})
		must(t, s.Init(t.Context()))
		if err := s.Start(t.Context()); !errors.Is(err, original) {
			t.Fatal(err)
		}
		if peer != nil {
			var b [1]byte
			_, err := peer.Read(b[:])
			if !errors.Is(err, io.EOF) {
				t.Fatal("failed probe leaked accepted connection", err)
			}
		}
		if s.Ready(t.Context()) {
			t.Fatal("failed probe ready")
		}
	}
}
