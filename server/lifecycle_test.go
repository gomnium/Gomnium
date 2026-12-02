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
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/gomnium/gomnium/controller"
	"github.com/gomnium/gomnium/router"
	"github.com/gomnium/gomnium/scheduler"
)

func TestRunSignals(t *testing.T) {
	if os.Getenv("GOMNIUM_SERVER_SIGNAL_CHILD") == "1" {
		s := newApp(t, Options{})
		done := make(chan error, 1)
		go func() { done <- s.Run(context.Background()) }()
		for s.State() != Running {
			time.Sleep(time.Millisecond)
		}
		fmt.Println("server-ready")
		must(t, <-done)
		if s.State() != Stopped {
			t.Fatal(s.State())
		}
		return
	}
	for _, signal := range []os.Signal{os.Interrupt, syscall.SIGTERM} {
		t.Run(signal.String(), func(t *testing.T) {
			executable, err := os.Executable()
			must(t, err)
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, executable, "-test.run=^TestRunSignals$")
			cmd.Env = append(os.Environ(), "GOMNIUM_SERVER_SIGNAL_CHILD=1")
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			stdout, err := cmd.StdoutPipe()
			must(t, err)
			must(t, cmd.Start())
			scanner := bufio.NewScanner(stdout)
			if !scanner.Scan() || scanner.Text() != "server-ready" {
				_ = cmd.Wait()
				t.Fatal("child did not become ready", stderr.String())
			}
			must(t, cmd.Process.Signal(signal))
			if err = cmd.Wait(); err != nil {
				t.Fatal(err, stderr.String())
			}
		})
	}
}

func request(t *testing.T, s *Server, method, path string) (int, string, http.Header) {
	t.Helper()
	req, err := http.NewRequest(method, "http://"+s.Address()+path, nil)
	must(t, err)
	req.Header.Set("Accept", "text/html")
	c := &http.Client{Timeout: time.Second}
	resp, err := c.Do(req)
	must(t, err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	must(t, err)
	return resp.StatusCode, string(body), resp.Header
}

func TestLifecycleRunAndGracefulShutdown(t *testing.T) {
	var order []string
	s := newApp(t, Options{Components: []Component{{Name: "service", Init: func(context.Context, *Server) error { order = append(order, "init"); return nil }, Start: func(context.Context) error { order = append(order, "start"); return nil }, Stop: func(context.Context) error { order = append(order, "stop"); return nil }}}})
	if s.State() != Created {
		t.Fatal(s.State())
	}
	if err := s.Start(t.Context()); !errors.Is(err, ErrState) {
		t.Fatal(err)
	}
	must(t, s.Init(t.Context()))
	must(t, s.Init(t.Context()))
	entered, release := make(chan struct{}), make(chan struct{})
	must(t, s.Router().GET("/slow", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
		_, _ = w.Write([]byte("finished"))
	})))
	must(t, s.Start(t.Context()))
	if s.http.ReadHeaderTimeout != s.c.HTTP.ReadHeaderTimeout || s.http.IdleTimeout != s.c.HTTP.IdleTimeout {
		t.Fatal("timeouts")
	}
	if err := s.Start(t.Context()); !errors.Is(err, ErrState) {
		t.Fatal(err)
	}
	if err := s.Init(t.Context()); !errors.Is(err, ErrState) {
		t.Fatal(err)
	}
	if code, body, _ := request(t, s, "GET", "/health/ready"); code != 200 || !strings.Contains(body, "ready") {
		t.Fatal(code, body)
	}
	response := make(chan string, 1)
	go func() { _, body, _ := request(t, s, "GET", "/slow"); response <- body }()
	<-entered
	stopped := make(chan error, 1)
	go func() { stopped <- s.Shutdown(context.Background()) }()
	deadline := time.After(time.Second)
	for s.State() != Stopping {
		select {
		case <-deadline:
			t.Fatal("shutdown did not begin")
		default:
			time.Sleep(time.Millisecond)
		}
	}
	if s.Ready(t.Context()) {
		t.Fatal("ready while stopping")
	}
	select {
	case <-stopped:
		t.Fatal("request was not drained")
	default:
	}
	close(release)
	if got := <-response; got != "finished" {
		t.Fatal(got)
	}
	must(t, <-stopped)
	must(t, s.Shutdown(t.Context()))
	if s.State() != Stopped || strings.Join(order, ",") != "init,start,stop" {
		t.Fatal(s.State(), order)
	}
	if err := s.Start(t.Context()); !errors.Is(err, ErrState) {
		t.Fatal(err)
	}
	for _, fn := range []func(context.Context) error{s.Init, s.Start, s.Shutdown, s.Run} {
		if err := fn(nil); !errors.Is(err, ErrConfiguration) {
			t.Fatal(err)
		}
	}
}

func TestRunCancellationAndServeError(t *testing.T) {
	s := newApp(t, Options{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	for s.State() != Running {
		select {
		case err := <-done:
			t.Fatal(err)
		default:
			time.Sleep(time.Millisecond)
		}
	}
	cancel()
	must(t, <-done)
	if s.State() != Stopped {
		t.Fatal(s.State())
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	must(t, l.Close())
	s = newApp(t, Options{Listener: l})
	if err = s.Run(t.Context()); err == nil || strings.Contains(err.Error(), "127.0.0.1") {
		t.Fatal(err)
	}
	ctx, cancel = context.WithCancel(context.Background())
	cancel()
	s = newApp(t, Options{})
	if err = s.Run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestStartupRollbackOrderAndFailures(t *testing.T) {
	original := errors.New("DO_NOT_LEAK original")
	cleanup := errors.New("DO_NOT_LEAK cleanup")
	for _, stage := range []string{"init", "start", "check", "router", "listen", "middleware"} {
		t.Run(stage, func(t *testing.T) {
			var order []string
			o := Options{Config: testConfig(), Components: []Component{
				{Name: "first", Init: func(context.Context, *Server) error { order = append(order, "init-first"); return nil }, Start: func(context.Context) error { order = append(order, "start-first"); return nil }, Stop: func(context.Context) error { order = append(order, "stop-first"); return cleanup }},
				{Name: "second", Init: func(context.Context, *Server) error {
					order = append(order, "init-second")
					if stage == "init" {
						return original
					}
					return nil
				}, Start: func(context.Context) error {
					order = append(order, "start-second")
					if stage == "start" {
						return original
					}
					return nil
				}, Stop: func(context.Context) error { order = append(order, "stop-second"); return nil }},
			}}
			if stage == "check" {
				o.Checks = []Check{func(context.Context) error { return original }}
			}
			if stage == "listen" {
				o.Config.Server.Host = "192.0.2.1"
			}
			if stage == "middleware" {
				o.Middleware = []router.Middleware{func(http.Handler) http.Handler { return nil }}
			}
			s := newApp(t, o)
			if stage == "router" {
				must(t, s.router.AddSecureRoute("GET", "/secure", http.NotFoundHandler(), router.RouteOptions{}))
			}
			err := s.Init(t.Context())
			if err == nil {
				err = s.Start(t.Context())
			}
			if err == nil || !errors.Is(err, cleanup) || strings.Contains(err.Error(), "DO_NOT_LEAK") || s.State() != Failed || s.Ready(t.Context()) {
				t.Fatal(err, s.State())
			}
			if stage == "init" || stage == "start" || stage == "check" {
				if !errors.Is(err, original) {
					t.Fatal(err)
				}
			}
			if len(order) < 2 || strings.Join(order[len(order)-2:], ",") != "stop-second,stop-first" {
				t.Fatal(order)
			}
			if s.listener != nil {
				c, e := net.DialTimeout("tcp", s.listener.Addr().String(), 20*time.Millisecond)
				if e == nil {
					c.Close()
					t.Fatal("listener remained open")
				}
			}
		})
	}
}

func TestConcurrentInitStartShutdown(t *testing.T) {
	entered := make(chan struct{})
	var stops atomic.Int32
	s := newApp(t, Options{Components: []Component{{Name: "wait", Init: func(ctx context.Context, _ *Server) error { close(entered); <-ctx.Done(); return ctx.Err() }, Stop: func(context.Context) error { stops.Add(1); return nil }}}})
	done := make(chan error, 1)
	go func() { done <- s.Init(context.Background()) }()
	<-entered
	if err := s.Init(t.Context()); !errors.Is(err, ErrState) {
		t.Fatal(err)
	}
	if err := s.Start(t.Context()); !errors.Is(err, ErrState) {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() { must(t, s.Shutdown(context.Background())) })
	}
	wg.Wait()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if stops.Load() != 1 || s.State() != Stopped {
		t.Fatal(stops.Load(), s.State())
	}
	// Waiting for a cooperative but temporarily busy setup is context-bounded.
	entered = make(chan struct{})
	release := make(chan struct{})
	s = newApp(t, Options{Components: []Component{{Name: "wait", Init: func(context.Context, *Server) error { close(entered); <-release; return nil }}}})
	go func() { done <- s.Init(context.Background()) }()
	<-entered
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	if err := s.Shutdown(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	close(release)
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	must(t, s.Shutdown(t.Context()))
}

func TestControllerBindingsAndReadiness(t *testing.T) {
	var broken atomic.Bool
	s := newApp(t, Options{Checks: []Check{func(context.Context) error {
		if broken.Load() {
			return errors.New("private network")
		}
		return nil
	}}})
	if _, err := s.NewBindings(); !errors.Is(err, ErrState) {
		t.Fatal(err)
	}
	must(t, s.Init(t.Context()))
	d, err := controller.NewDescriptor(controller.Metadata{ID: "employees", Title: "Employees", SourceLanguage: "en", Actions: []controller.ActionMetadata{{ID: "list", Label: "List", RouteNames: []string{"employees.list"}}}})
	must(t, err)
	b, err := s.NewBindings(d)
	must(t, err)
	bound, err := b.Bind("employees", "list", func(c *controller.Context) error { return c.JSON(200, map[string]bool{"ok": true}) })
	must(t, err)
	must(t, bound.Handle(nil, "GET", "/api/employees", router.RouteOptions{Name: "employees.list"}))
	if _, err = s.NewBindings(d); !errors.Is(err, ErrState) {
		t.Fatal(err)
	}
	must(t, s.Start(t.Context()))
	if code, body, _ := request(t, s, "GET", "/api/employees"); code != 200 || body != "{\"ok\":true}\n" {
		t.Fatal(code, body)
	}
	broken.Store(true)
	if code, body, _ := request(t, s, "GET", "/health/ready"); code != 503 || strings.Contains(body, "private") {
		t.Fatal(code, body)
	}
	if code, _, _ := request(t, s, "GET", "/health/live"); code != 200 {
		t.Fatal(code)
	}
	if err = s.Router().GET("/late", http.NotFoundHandler()); !errors.Is(err, router.ErrFinalized) {
		t.Fatal(err)
	}
	s = newApp(t, Options{})
	must(t, s.Init(t.Context()))
	_, err = s.NewBindings(d)
	must(t, err)
	if err = s.Start(t.Context()); !errors.Is(err, router.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestGracefulDeadlineForcesConnectionClose(t *testing.T) {
	c := testConfig()
	c.Server.ShutdownTimeout = 20 * time.Millisecond
	entered, done := make(chan struct{}), make(chan struct{})
	s := newApp(t, Options{Config: c})
	must(t, s.Init(t.Context()))
	must(t, s.Router().GET("/wait", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { close(entered); <-r.Context().Done(); close(done) })))
	must(t, s.Start(t.Context()))
	go func() {
		resp, err := http.Get("http://" + s.Address() + "/wait")
		if err == nil {
			resp.Body.Close()
		}
	}()
	<-entered
	if err := s.Shutdown(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("connection was not cancelled")
	}
	if err := s.Shutdown(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

func TestExpiredHTTPBudgetStillCancelsScheduler(t *testing.T) {
	c := testConfig()
	c.Server.ShutdownTimeout = 20 * time.Millisecond
	c.Scheduler.Enabled = true
	s := newApp(t, Options{Config: c})
	must(t, s.Init(t.Context()))
	p, err := s.Scheduler()
	must(t, err)
	started, cancelled := make(chan struct{}), make(chan struct{})
	_, err = p.Add(scheduler.JobSpec{Singleton: true, Schedule: scheduler.IntervalSchedule{Every: 10 * time.Millisecond}}, func(ctx context.Context) error { close(started); <-ctx.Done(); close(cancelled); return ctx.Err() })
	must(t, err)
	entered, handlerDone := make(chan struct{}), make(chan struct{})
	must(t, s.Router().GET("/wait", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { close(entered); <-r.Context().Done(); close(handlerDone) })))
	must(t, s.Start(t.Context()))
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("scheduler job did not start")
	}
	go func() {
		response, err := http.Get("http://" + s.Address() + "/wait")
		if err == nil {
			response.Body.Close()
		}
	}()
	<-entered
	if err = s.Shutdown(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	select {
	case <-cancelled:
	case <-time.After(time.Second):
		t.Fatal("deadline prevented Scheduler cancellation")
	}
	select {
	case <-handlerDone:
	case <-time.After(time.Second):
		t.Fatal("HTTP context not cancelled")
	}
	deadline := time.After(time.Second)
	for p.Status() != scheduler.Closed {
		select {
		case <-deadline:
			t.Fatal("native scheduler did not finish shutdown")
		default:
			time.Sleep(time.Millisecond)
		}
	}
}
