package controller_test

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gomnium/gomnium/controller"
)

// External implementation: only the public Renderer contract is required.
type csvRenderer struct{}

func (*csvRenderer) Render(w http.ResponseWriter, r *http.Request, status int, data any) error {
	rows, ok := data.([][]string)
	if !ok {
		return errors.New("CSV needs rows")
	}
	var b bytes.Buffer
	writer := csv.NewWriter(&b)
	if err := writer.WriteAll(rows); err != nil {
		return err
	}
	if err := r.Context().Err(); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.WriteHeader(status)
	_, err := io.Copy(w, &b)
	return err
}

var _ controller.Renderer = (*csvRenderer)(nil)

type renderFunc func(http.ResponseWriter, *http.Request, int, any) error

func (f renderFunc) Render(w http.ResponseWriter, r *http.Request, s int, v any) error {
	return f(w, r, s, v)
}

func TestRendererSelection(t *testing.T) {
	app, err := controller.New(controller.Options{Renderer: controller.TextRenderer{}})
	must(t, err)
	scope, err := app.With(controller.WithRenderer(&csvRenderer{}))
	must(t, err)
	text := func(c *controller.Context) error { return c.Render(202, "application") }
	csvAction := func(c *controller.Context) error {
		return c.Render(200, [][]string{{"name", "note"}, {"Ada", "one,two"}})
	}
	wantResponse(t, request(app.Action(text), "GET", ""), 202, "application")
	w := request(scope.Action(csvAction), "GET", "")
	wantResponse(t, w, 200, "Ada,\"one,two\"")
	if w.Header().Get("Content-Type") != "text/csv; charset=utf-8" {
		t.Fatal(w.Header())
	}
	wantResponse(t, request(scope.Action(text, controller.WithRenderer(controller.TextRenderer{})), "GET", ""), 202, "application")
	wantResponse(t, request(scope.Action(func(c *controller.Context) error { return c.JSON(201, map[string]int{"n": 1}) }), "GET", ""), 201, `{"n":1}`)
	wantResponse(t, request(app.Action(func(c *controller.Context) error { return c.RenderWith(&csvRenderer{}, 200, [][]string{{"explicit"}}) }), "GET", ""), 200, "explicit")
	wantResponse(t, request(controller.Action(func(c *controller.Context) error { return c.Render(200, "JSON default") }), "GET", ""), 200, `"JSON default"`)
	// No automatic Accept negotiation changes the developer's configured format.
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Accept", "application/xml")
	w = httptest.NewRecorder()
	app.Action(text).ServeHTTP(w, req)
	wantResponse(t, w, 202, "application")
}

func TestResponsesAndErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		fn     controller.Func
		status int
		body   string
	}{
		{"json", func(c *controller.Context) error { return c.JSON(201, map[string]string{"name": "<Ada>"}) }, 201, `\u003cAda\u003e`},
		{"text", func(c *controller.Context) error { return c.Text(202, "plain") }, 202, "plain"},
		{"no content", func(c *controller.Context) error { return c.NoContent(204) }, 204, ""},
		{"redirect", func(c *controller.Context) error { return c.Redirect(303, "/employees") }, 303, "/employees"},
		{"encoding", func(c *controller.Context) error { return c.JSON(200, make(chan int)) }, 500, "internal_error"},
		{"invalid text", func(c *controller.Context) error {
			return c.RenderWith(controller.TextRenderer{}, 200, struct{ Secret string }{"private"})
		}, 500, "internal_error"},
		{"nil renderer", func(c *controller.Context) error { return c.RenderWith(nil, 200, "x") }, 500, "internal_error"},
		{"invalid status", func(c *controller.Context) error { return c.JSON(199, "x") }, 500, "internal_error"},
		{"invalid redirect", func(c *controller.Context) error { return c.Redirect(200, "/") }, 500, "internal_error"},
		{"unexpected", func(*controller.Context) error { return errors.New("SQL password=private") }, 500, "internal_error"},
		{"committed", func(c *controller.Context) error {
			if err := c.Text(201, "first"); err != nil {
				return err
			}
			return c.JSON(200, "second")
		}, 201, "first"},
		{"native", func(c *controller.Context) error {
			c.Writer.WriteHeader(202)
			_, err := c.Writer.Write([]byte("native"))
			if err != nil {
				return err
			}
			return errors.New("private")
		}, 202, "native"},
		{"staged", func(c *controller.Context) error {
			c.Writer.Header().Set("Content-Encoding", "gzip")
			c.Writer.Header().Set("Content-Disposition", "attachment")
			return errors.New("private")
		}, 500, "internal_error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := request(controller.Action(tc.fn), "GET", "")
			wantResponse(t, w, tc.status, tc.body)
			if strings.Contains(w.Body.String(), "private") {
				t.Fatal("leak")
			}
			if tc.name == "staged" && (w.Header().Get("Content-Encoding") != "" || w.Header().Get("Content-Disposition") != "") {
				t.Fatal(w.Header())
			}
		})
	}
	for _, status := range []int{400, 401, 403, 404, 409, 422, 500} {
		w := request(controller.Action(func(*controller.Context) error {
			return errors.Join(errors.New("private"), &controller.HTTPError{Status: status, Code: "safe", Message: "Safe message", Cause: errors.New("secret")})
		}), "GET", "")
		wantResponse(t, w, status, "Safe message")
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(w.Header())
		}
	}
	for _, e := range []*controller.HTTPError{{Status: 200, Code: "bad"}, {Status: 600, Code: "bad"}, {Status: 404, Code: "BAD!"}, nil} {
		w := request(controller.Action(func(*controller.Context) error { return e }), "GET", "")
		wantResponse(t, w, 500, "internal_error")
	}
	cause := errors.New("cause")
	e := &controller.HTTPError{Status: 409, Code: "conflict", Cause: cause}
	if !errors.Is(e, cause) || e.Error() != "controller: Conflict" {
		t.Fatal(e)
	}
	var nilErr *controller.HTTPError
	if nilErr.Error() == "" || nilErr.Unwrap() != nil {
		t.Fatal("nil error contract")
	}
	// A custom error format receives only a safe problem, not the private cause.
	observed := 0
	a, err := controller.New(controller.Options{OnError: func(*http.Request, error) { observed++ }, ErrorHandler: func(c *controller.Context, p controller.Problem) error {
		return c.Text(p.Status, p.Code+": "+p.Message)
	}})
	must(t, err)
	w := request(a.Action(func(*controller.Context) error { return cause }), "GET", "")
	wantResponse(t, w, 500, "internal_error: Internal Server Error")
	if observed != 1 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/plain") {
		t.Fatal(observed, w.Header())
	}
	for _, committed := range []bool{false, true} {
		a, err = controller.New(controller.Options{ErrorHandler: func(c *controller.Context, p controller.Problem) error {
			if committed {
				_, _ = c.Writer.Write([]byte("partial"))
			} else {
				c.Writer.Header().Set("Content-Encoding", "bad")
			}
			return errors.New("error handler failure")
		}})
		must(t, err)
		w = request(a.Action(func(*controller.Context) error { return cause }), "GET", "")
		if committed {
			wantResponse(t, w, 200, "partial")
			if strings.Contains(w.Body.String(), "internal_error") {
				t.Fatal("double write")
			}
		} else {
			wantResponse(t, w, 500, "internal_error")
			if w.Header().Get("Content-Encoding") != "" {
				t.Fatal(w.Header())
			}
		}
	}
}

func TestHEADAndBodylessStatuses(t *testing.T) {
	for _, renderer := range []controller.Renderer{controller.JSONRenderer{}, controller.TextRenderer{}, &csvRenderer{}} {
		data := any("hello")
		if _, ok := renderer.(*csvRenderer); ok {
			data = [][]string{{"hello"}}
		}
		h := controller.Action(func(c *controller.Context) error { return c.RenderWith(renderer, 200, data) })
		w := request(h, "HEAD", "")
		if w.Code != 200 || w.Body.Len() != 0 {
			t.Fatal(w.Code, w.Body)
		}
	}
	for _, status := range []int{204, 205, 304} {
		for _, renderer := range []controller.Renderer{controller.JSONRenderer{}, controller.TextRenderer{}, renderFunc(func(w http.ResponseWriter, r *http.Request, s int, v any) error {
			w.WriteHeader(s)
			_, err := w.Write([]byte("forbidden"))
			return err
		})} {
			w := request(controller.Action(func(c *controller.Context) error { return c.RenderWith(renderer, status, make(chan int)) }), "GET", "")
			if w.Code != status || w.Body.Len() != 0 || w.Header().Get("Content-Length") != "" {
				t.Fatal(status, w.Code, w.Header(), w.Body)
			}
		}
	}
	w := request(controller.Action(func(*controller.Context) error { return &controller.HTTPError{Status: 404, Code: "not_found"} }), "HEAD", "")
	if w.Code != 404 || w.Body.Len() != 0 {
		t.Fatal(w.Code, w.Body)
	}
	w = request(controller.Action(func(c *controller.Context) error { return c.Redirect(303, "/items") }), "HEAD", "")
	if w.Code != 303 || w.Body.Len() != 0 || w.Header().Get("Location") != "/items" {
		t.Fatal(w.Code, w.Header())
	}
	// Real net/http also enforces HEAD, and the same JSON representation length.
	server := httptest.NewServer(controller.Action(func(c *controller.Context) error { return c.JSON(200, map[string]string{"value": "yes"}) }))
	defer server.Close()
	resp, err := server.Client().Head(server.URL)
	must(t, err)
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	must(t, err)
	if len(b) != 0 || resp.ContentLength != 16 {
		t.Fatal(string(b), resp.ContentLength)
	}
}

// All standard capabilities remain available, while every output path is tracked.
type capabilityWriter struct {
	*httptest.ResponseRecorder
	hijackError error
	readFrom    int
}

func (w *capabilityWriter) FlushError() error { w.Flush(); return nil }
func (w *capabilityWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return nil, nil, w.hijackError
}
func (w *capabilityWriter) ReadFrom(r io.Reader) (int64, error) {
	w.readFrom++
	return io.Copy(w.ResponseRecorder, r)
}

type readerOnly struct{ io.Reader }

func TestWriterCapabilitiesAndStreaming(t *testing.T) {
	for _, method := range []string{"GET", "HEAD"} {
		w := &capabilityWriter{ResponseRecorder: httptest.NewRecorder()}
		h := controller.Action(func(c *controller.Context) error {
			if c.Committed() {
				t.Fatal("premature commitment")
			}
			n, err := c.Writer.(io.ReaderFrom).ReadFrom(readerOnly{strings.NewReader("stream")})
			must(t, err)
			if n != 6 || !c.Committed() {
				t.Fatal(n)
			}
			c.Writer.WriteHeader(409) // ignored after implicit 200
			_, err = io.WriteString(c.Writer, "tail")
			must(t, err)
			c.Writer.(http.Flusher).Flush()
			must(t, http.NewResponseController(c.Writer).Flush())
			return errors.New("failed after streaming")
		})
		h.ServeHTTP(w, httptest.NewRequest(method, "/", nil))
		if method == "GET" {
			wantResponse(t, w.ResponseRecorder, 200, "streamtail")
		} else if w.Body.Len() != 0 {
			t.Fatal("HEAD body")
		}
		if w.readFrom != 0 || !w.Flushed {
			t.Fatal(w.readFrom, w.Flushed)
		}
	}
	for _, failure := range []error{nil, errors.New("hijack failed")} {
		w := &capabilityWriter{ResponseRecorder: httptest.NewRecorder(), hijackError: failure}
		controller.Action(func(c *controller.Context) error {
			_, _, err := c.Writer.(http.Hijacker).Hijack()
			return errors.Join(err, errors.New("after hijack"))
		}).ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
		if failure == nil && w.Body.Len() != 0 {
			t.Fatal("hijacked response rewritten")
		}
		if failure != nil {
			wantResponse(t, w.ResponseRecorder, 500, "internal_error")
		}
	}
	for _, flushError := range []bool{false, true} {
		w := &capabilityWriter{ResponseRecorder: httptest.NewRecorder()}
		controller.Action(func(c *controller.Context) error {
			if flushError {
				return http.NewResponseController(c.Writer).Flush()
			}
			c.Writer.(http.Flusher).Flush()
			return errors.New("flushed")
		}).ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
		if !w.Flushed || w.Body.Len() != 0 {
			t.Fatal("flush lost or overwritten")
		}
	}
}

type failingWriter struct{ header http.Header }

func (w *failingWriter) Header() http.Header     { return w.header }
func (*failingWriter) WriteHeader(int)           {}
func (*failingWriter) Write([]byte) (int, error) { return 0, errors.New("transport failure") }
func TestWriteFailureObservation(t *testing.T) {
	for _, renderer := range []controller.Renderer{controller.JSONRenderer{}, controller.TextRenderer{}} {
		count := 0
		a, err := controller.New(controller.Options{Renderer: renderer, OnError: func(*http.Request, error) { count++ }})
		must(t, err)
		a.Action(func(c *controller.Context) error { return c.Render(200, "data") }).ServeHTTP(&failingWriter{http.Header{}}, httptest.NewRequest("GET", "/", nil))
		if count != 1 {
			t.Fatal(count)
		}
	}
}
