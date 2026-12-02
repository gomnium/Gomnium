package controller_test

import (
	"context"
	"errors"
	"fmt"
	"io"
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

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func request(h http.Handler, method, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "/", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
func wantResponse(t *testing.T, w *httptest.ResponseRecorder, status int, body string) {
	t.Helper()
	if w.Code != status || !strings.Contains(w.Body.String(), body) {
		t.Fatalf("response %d %s, want %d %q", w.Code, w.Body, status, body)
	}
}

type employees struct{ calls atomic.Int32 }

func (e *employees) List(c *controller.Context) error {
	e.calls.Add(1)
	c.Writer.Header().Set("X-Request", c.Request.URL.Query().Get("request"))
	return c.JSON(200, map[string]string{"id": c.Request.PathValue("id")})
}
func (e *employees) Create(c *controller.Context) error {
	e.calls.Add(1)
	return c.Text(201, "created")
}

func TestDirectRegistrationAndIsolation(t *testing.T) {
	r, err := router.New("stdlib", stdlib.Options{})
	must(t, err)
	g, err := r.Group("/api")
	must(t, err)
	v, err := g.Group("/v1")
	must(t, err)
	first, second := &employees{}, &employees{}
	must(t, v.GET("/employees/{id}", controller.Action(first.List)))
	must(t, v.POST("/employees/{id}", controller.Action(first.Create)))
	must(t, v.GET("/other/{id}", controller.Action(second.List)))
	must(t, r.GET("/native", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(202) })))
	if err = r.GET("/nil", http.HandlerFunc(nil)); !errors.Is(err, router.ErrInvalidRoute) {
		t.Fatal(err)
	}
	if err = v.GET("/employees/{id}", controller.Action(first.List)); !errors.Is(err, router.ErrConflict) {
		t.Fatal(err)
	}
	h, err := r.Finalize()
	must(t, err)
	if err = r.GET("/late", controller.Action(first.List)); !errors.Is(err, router.ErrFinalized) {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range 48 {
		wg.Go(func() {
			id := fmt.Sprint(i)
			req := httptest.NewRequest("GET", "/api/v1/employees/"+id+"?request="+id, nil)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != 200 || w.Header().Get("X-Request") != id || w.Body.String() != fmt.Sprintf("{\"id\":%q}\n", id) {
				t.Errorf("request leakage: %d %v %s", w.Code, w.Header(), w.Body)
			}
		})
	}
	wg.Wait()
	for _, tc := range []struct {
		method, path string
		status       int
	}{{"POST", "/api/v1/employees/1", 201}, {"PUT", "/api/v1/employees/1", 405}, {"OPTIONS", "/api/v1/employees/1", 405}, {"HEAD", "/api/v1/employees/1", 200}, {"GET", "/api/v1/other/1", 200}, {"GET", "/native", 202}, {"GET", "/absent", 404}} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.status {
			t.Fatal(tc, w.Code)
		}
		if tc.status == 405 && (!strings.Contains(w.Header().Get("Allow"), "GET") || !strings.Contains(w.Header().Get("Allow"), "POST")) {
			t.Fatal(w.Header())
		}
		if tc.method == "HEAD" && w.Body.Len() != 0 {
			t.Fatal("HEAD body")
		}
	}
	if first.calls.Load() != 50 || second.calls.Load() != 1 {
		t.Fatal(first.calls.Load(), second.calls.Load())
	}
}

func TestConfiguration(t *testing.T) {
	var typedNil *csvRenderer
	for _, o := range []controller.Options{{MaxBodyBytes: -1}, {Renderer: typedNil}, {Language: controller.NegotiateLanguage}, {ActionID: "missing"}} {
		if _, err := controller.New(o); !errors.Is(err, controller.ErrConfiguration) {
			t.Fatal(err)
		}
	}
	var absent *controller.Adapter
	if _, err := absent.With(); !errors.Is(err, controller.ErrConfiguration) {
		t.Fatal(err)
	}
	if _, err := absent.Handler(func(*controller.Context) error { return nil }); !errors.Is(err, controller.ErrConfiguration) {
		t.Fatal(err)
	}
	for _, option := range []controller.Option{nil, controller.WithRenderer(nil), controller.WithRenderer(typedNil), func(*controller.Options) error { return errors.New("bad config") }, controller.WithMetadata(nil, "list")} {
		if h, err := controller.Handler(func(*controller.Context) error { return nil }, option); err == nil || h != nil {
			t.Fatal("accepted invalid option")
		}
		expectConstructionPanic(t, func() { controller.Action(func(*controller.Context) error { return nil }, option) }, nil)
	}
	if _, err := controller.Handler(nil); !errors.Is(err, controller.ErrConfiguration) {
		t.Fatal(err)
	}
	expectConstructionPanic(t, func() { controller.Action(nil) }, controller.ErrConfiguration)
	a, err := controller.New(controller.Options{})
	must(t, err)
	expectConstructionPanic(t, func() { a.Action(nil) }, controller.ErrConfiguration)
	panicAction := controller.Action(func(*controller.Context) error { panic("application panic") })
	func() {
		defer func() {
			if recover() != "application panic" {
				t.Error("panic was hidden")
			}
		}()
		request(panicAction, "GET", "")
	}()
}

func TestJSONDecoding(t *testing.T) {
	type input struct {
		Name string `json:"name"`
	}
	validatorCalls := 0
	a, err := controller.New(controller.Options{MaxBodyBytes: 40, RejectUnknownFields: true, Validator: func(ctx context.Context, v any) error {
		validatorCalls++
		if v.(*input).Name == "" {
			return &controller.HTTPError{Status: 422, Code: "required", Message: "Name is required"}
		}
		return nil
	}})
	must(t, err)
	h := a.Action(func(c *controller.Context) error {
		var v input
		if err := c.DecodeJSON(&v); err != nil {
			return err
		}
		return c.JSON(201, v)
	})
	for _, tc := range []struct {
		body, content, encoding, code string
		status                        int
	}{
		{`{"name":"Ada"}`, "application/json; charset=UTF-8", "", "Ada", 201},
		{`{"name":"Ada"}`, "application/problem+json", "identity", "Ada", 201},
		{`{"name":`, "application/json", "", "invalid_json", 400},
		{`{"other":1}`, "application/json", "", "invalid_json", 400},
		{`{"name":"Ada"} {}`, "application/json", "", "invalid_json", 400},
		{`{"name":"Ada"} garbage`, "application/json", "", "invalid_json", 400},
		{strings.Repeat(" ", 41), "application/json", "", "body_too_large", 413},
		{"", "application/json", "", "empty_body", 400},
		{" \n\t", "application/json", "", "empty_body", 400},
		{"null", "application/json", "", "invalid_json", 400},
		{`{"name":5}`, "application/json", "", "invalid_json", 400},
		{`{}`, "application/json", "", "required", 422},
		{`{}`, "text/plain", "", "unsupported_media_type", 415},
		{`{}`, "", "", "unsupported_media_type", 415},
		{`{}`, "application/json; charset=latin1", "", "unsupported_media_type", 415},
		{`{}`, "application/json", "gzip", "unsupported_media_type", 415},
	} {
		t.Run(fmt.Sprintf("%d-%s-%s", tc.status, tc.body, tc.content), func(t *testing.T) {
			req := httptest.NewRequest("POST", "/", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", tc.content)
			req.Header.Set("Content-Encoding", tc.encoding)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			wantResponse(t, w, tc.status, tc.code)
		})
	}
	if validatorCalls != 3 {
		t.Fatal("validation ran before valid decode", validatorCalls)
	}
	permissive := controller.Action(func(c *controller.Context) error {
		var v input
		if err := c.DecodeJSON(&v); err != nil {
			return err
		}
		return c.NoContent(204)
	})
	wantResponse(t, request(permissive, "POST", `{"unknown":1}`), 204, "")
	for _, dst := range []any{nil, input{}, (*input)(nil)} {
		h := controller.Action(func(c *controller.Context) error { return c.DecodeJSON(dst) })
		w := request(h, "POST", `{}`)
		wantResponse(t, w, 500, "internal_error")
		if strings.Contains(w.Body.String(), "Unmarshal") {
			t.Fatal("decoder internals leaked")
		}
	}
	req := httptest.NewRequest("POST", "/", nil)
	req.Body = nil
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	wantResponse(t, w, 400, "empty_body")
	req.Body = io.NopCloser(failedReader{})
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	wantResponse(t, w, 400, "invalid_body")
}

type failedReader struct{}

func (failedReader) Read([]byte) (int, error) { return 0, errors.New("private reader failure") }

type cancelBody struct{ cancel context.CancelFunc }

func (b cancelBody) Read([]byte) (int, error) { b.cancel(); return 0, io.EOF }
func (cancelBody) Close() error               { return nil }
func TestCancellation(t *testing.T) {
	var calls atomic.Int32
	h := controller.Action(func(c *controller.Context) error { calls.Add(1); var v any; return c.DecodeJSON(&v) })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest("POST", "/", nil).WithContext(ctx)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if calls.Load() != 0 || w.Body.Len() != 0 {
		t.Fatal("canceled request ran")
	}
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	req = httptest.NewRequest("POST", "/", nil).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	req.Body = cancelBody{cancel}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if calls.Load() != 1 || w.Body.Len() != 0 {
		t.Fatal("canceled read wrote response")
	}
	for _, fn := range []controller.Func{
		func(c *controller.Context) error { cancel(); return c.JSON(200, "x") },
		func(c *controller.Context) error { cancel(); _, err := c.Writer.Write([]byte("x")); return err },
		func(c *controller.Context) error { cancel(); return c.NoContent(204) },
	} {
		ctx, cancel = context.WithCancel(context.Background())
		defer cancel()
		w = httptest.NewRecorder()
		controller.Action(fn).ServeHTTP(w, httptest.NewRequest("GET", "/", nil).WithContext(ctx))
		if w.Body.Len() != 0 {
			t.Fatal("canceled write")
		}
	}
}
