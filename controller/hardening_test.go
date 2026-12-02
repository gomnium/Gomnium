package controller_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/gomnium/gomnium/controller"
	"github.com/gomnium/gomnium/router"
	"github.com/gomnium/gomnium/router/stdlib"
)

func expectConstructionPanic(t *testing.T, construct func(), target error) {
	t.Helper()
	defer func() {
		recovered := recover()
		err, ok := recovered.(error)
		if !ok || err == nil || target != nil && !errors.Is(err, target) {
			t.Errorf("construction panic = %v, want error %v", recovered, target)
		}
	}()
	construct()
	t.Fatal("invalid initialization convenience did not panic")
}

func TestConstructionErrorVisibility(t *testing.T) {
	sentinel := errors.New("application option conflict")
	var typedNil *csvRenderer
	fn := func(c *controller.Context) error { return c.NoContent(204) }
	d, err := controller.NewDescriptor(metadata())
	must(t, err)
	cases := []struct {
		name       string
		fn         controller.Func
		options    []controller.Option
		cause      error
		diagnostic string
	}{
		{"nil action", nil, nil, controller.ErrConfiguration, "nil action"},
		{"nil renderer", fn, []controller.Option{controller.WithRenderer(nil)}, controller.ErrConfiguration, "Renderer"},
		{"typed nil renderer", fn, []controller.Option{controller.WithRenderer(typedNil)}, controller.ErrConfiguration, "Renderer"},
		{"nil option", fn, []controller.Option{nil}, controller.ErrConfiguration, "Option"},
		{"custom option error", fn, []controller.Option{func(*controller.Options) error { return sentinel }}, sentinel, "application option conflict"},
		{"conflicting metadata", fn, []controller.Option{controller.WithMetadata(d, "list"), controller.WithMetadata(d, "internal")}, controller.ErrConfiguration, "conflicting action metadata"},
		{"custom metadata mutation", fn, []controller.Option{controller.WithMetadata(d, "list"), func(o *controller.Options) error { o.ActionID = "internal"; return nil }}, controller.ErrConfiguration, "conflicting action metadata"},
	}
	app, err := controller.New(controller.Options{})
	must(t, err)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, checked := range []func(controller.Func, ...controller.Option) (http.HandlerFunc, error){controller.Handler, app.Handler} {
				h, err := checked(tc.fn, tc.options...)
				if h != nil || !errors.Is(err, tc.cause) || !strings.Contains(err.Error(), tc.diagnostic) {
					t.Fatalf("got handler/error %v/%v", h != nil, err)
				}
			}
			for _, convenient := range []func(controller.Func, ...controller.Option) http.HandlerFunc{controller.Action, controller.MustAction, app.Action, app.MustAction} {
				expectConstructionPanic(t, func() { convenient(tc.fn, tc.options...) }, tc.cause)
			}
		})
	}
	r, err := router.New("stdlib", stdlib.Options{})
	must(t, err)
	registered := false
	expectConstructionPanic(t, func() {
		_ = r.GET("/invalid", controller.Action(fn, func(*controller.Options) error { return sentinel }))
		registered = true
	}, sentinel)
	if registered || len(r.Routes()) != 0 {
		t.Fatal("invalid action reached Router")
	}
	// Valid conveniences finish construction before ordinary request execution.
	for _, construct := range []func(controller.Func, ...controller.Option) http.HandlerFunc{controller.Action, controller.MustAction, app.Action, app.MustAction} {
		wantResponse(t, request(construct(fn), "GET", ""), 204, "")
	}
}

func TestResponseCompletionPolicy(t *testing.T) {
	silent := renderFunc(func(w http.ResponseWriter, r *http.Request, status int, v any) error {
		w.Header().Set("X-Staged", "yes")
		return nil
	})
	for _, strict := range []bool{false, true} {
		for _, method := range []string{"GET", "HEAD"} {
			for _, fn := range []controller.Func{func(*controller.Context) error { return nil }, func(c *controller.Context) error { return c.RenderWith(silent, 200, nil) }} {
				var observed error
				app, err := controller.New(controller.Options{StrictResponse: strict, OnError: func(_ *http.Request, err error) { observed = err }})
				must(t, err)
				w := request(app.Action(fn), method, "")
				if strict {
					wantResponse(t, w, 500, "")
					if !errors.Is(observed, controller.ErrMissingResponse) {
						t.Fatal(observed)
					}
				} else {
					if w.Code != 200 || w.Body.Len() != 0 || observed != nil {
						t.Fatal(w.Code, w.Body, observed)
					}
				}
				if method == "HEAD" && w.Body.Len() != 0 {
					t.Fatal("HEAD response body")
				}
			}
		}
	}
	// Custom error formatting receives the same safe problem for missing output.
	app, err := controller.New(controller.Options{StrictResponse: true, ErrorHandler: func(c *controller.Context, p controller.Problem) error { return c.Text(p.Status, p.Code) }})
	must(t, err)
	wantResponse(t, request(app.Action(func(*controller.Context) error { return nil }), "GET", ""), 500, "internal_error")
	// Explicit, native, bodyless and external renderer completions are accepted.
	for _, tc := range []struct {
		fn     controller.Func
		status int
	}{
		{func(c *controller.Context) error { return c.NoContent(204) }, 204},
		{func(c *controller.Context) error { return c.JSON(200, "json") }, 200},
		{func(c *controller.Context) error { return c.Text(202, "text") }, 202},
		{func(c *controller.Context) error { return c.RenderWith(&csvRenderer{}, 201, [][]string{{"external"}}) }, 201},
		{func(c *controller.Context) error { return c.Redirect(303, "/items") }, 303},
		{func(c *controller.Context) error { c.Writer.WriteHeader(304); return nil }, 304},
		{func(c *controller.Context) error { _, err := c.Writer.Write([]byte("native")); return err }, 200},
	} {
		for _, method := range []string{"GET", "HEAD"} {
			observed := 0
			strict, err := controller.New(controller.Options{StrictResponse: true, OnError: func(*http.Request, error) { observed++ }})
			must(t, err)
			w := request(strict.Action(tc.fn), method, "")
			if w.Code != tc.status || observed != 0 {
				t.Fatal(w.Code, observed)
			}
			if method == "HEAD" && w.Body.Len() != 0 {
				t.Fatal("HEAD body")
			}
		}
	}
	// Committed failures retain their response and original error, never a second one.
	sentinel := errors.New("private action failure")
	var observed error
	app, err = controller.New(controller.Options{StrictResponse: true, OnError: func(_ *http.Request, err error) { observed = err }})
	must(t, err)
	w := request(app.Action(func(c *controller.Context) error { must(t, c.Text(202, "partial")); return sentinel }), "GET", "")
	if observed != sentinel || w.Code != 202 || w.Body.String() != "partial" {
		t.Fatal(observed, w.Code, w.Body)
	}
	observed = nil
	wantResponse(t, request(app.Action(func(*controller.Context) error { return sentinel }), "GET", ""), 500, "internal_error")
	if observed != sentinel {
		t.Fatal("original error replaced", observed)
	}
	// Cancellation isn't diagnosed as an omitted response.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	observed = nil
	req := httptest.NewRequest("GET", "/", nil).WithContext(ctx)
	w = httptest.NewRecorder()
	app.Action(func(*controller.Context) error { cancel(); return nil }).ServeHTTP(w, req)
	if w.Body.Len() != 0 || observed != nil {
		t.Fatal(w.Body, observed)
	}
	// Strict Controller configuration never changes separately registered native handlers.
	r, err := router.New("stdlib", stdlib.Options{})
	must(t, err)
	must(t, r.GET("/", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})))
	h, err := r.Finalize()
	must(t, err)
	wantResponse(t, request(h, "GET", ""), 200, "")
}

func TestStrictStreamingAndConcurrentRequests(t *testing.T) {
	var observed atomic.Int32
	app, err := controller.New(controller.Options{StrictResponse: true, OnError: func(*http.Request, error) { observed.Add(1) }})
	must(t, err)
	for _, fn := range []controller.Func{
		func(c *controller.Context) error { c.Writer.(http.Flusher).Flush(); return nil },
		func(c *controller.Context) error { return http.NewResponseController(c.Writer).Flush() },
		func(c *controller.Context) error { _, _, err := c.Writer.(http.Hijacker).Hijack(); return err },
	} {
		w := &capabilityWriter{ResponseRecorder: httptest.NewRecorder()}
		app.Action(fn).ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
		if observed.Load() != 0 || w.Body.Len() != 0 {
			t.Fatal("valid streaming/hijacking rejected", observed.Load(), w.Body)
		}
	}
	// A single handler alternates request-local failures and successful external rendering.
	h := app.Action(func(c *controller.Context) error {
		if c.Request.Header.Get("X-Empty") == "yes" {
			return nil
		}
		return c.RenderWith(&csvRenderer{}, 200, [][]string{{"ok"}})
	})
	var wg sync.WaitGroup
	for i := range 32 {
		wg.Go(func() {
			req := httptest.NewRequest("GET", "/", nil)
			if i%2 == 0 {
				req.Header.Set("X-Empty", "yes")
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if i%2 == 0 {
				wantResponse(t, w, 500, "internal_error")
			} else {
				wantResponse(t, w, 200, "ok")
			}
		})
	}
	wg.Wait()
	if observed.Load() != 16 {
		t.Fatal("response state leaked", observed.Load())
	}
}
