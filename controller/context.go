package controller

import (
	"bufio"
	"io"
	"net"
	"net/http"

	"github.com/felixge/httpsnoop"
	"github.com/gomnium/gomnium/locale"
)

// Context belongs to one request and must not be retained or used concurrently.
// Request preserves native Context, PathValue, URL.Query, Header and cancellation.
// Writer preserves standard optional capabilities, including streaming and
// hijacking. Write through this writer; unwrapping and writing bypasses tracking.
// Outer middleware must not commit a response and then invoke an action.
type Context struct {
	Writer    http.ResponseWriter
	Request   *http.Request
	options   Options
	committed bool
	completed bool
	status    int
	snapshot  *locale.Snapshot
	language  string
}

func newContext(w http.ResponseWriter, r *http.Request, o Options) *Context {
	c := &Context{Request: r, options: o}
	c.Writer = httpsnoop.Wrap(w, httpsnoop.Hooks{
		WriteHeader: func(next httpsnoop.WriteHeaderFunc) httpsnoop.WriteHeaderFunc {
			return func(status int) {
				if c.committed {
					return
				}
				// Informational responses other than protocol switching do not commit.
				if status >= 200 || status == http.StatusSwitchingProtocols {
					c.committed, c.status = true, status
				}
				if !bodyAllowed(status) && status >= 200 {
					w.Header().Del("Content-Length")
					w.Header().Del("Transfer-Encoding")
				}
				next(status)
			}
		},
		Write: func(next httpsnoop.WriteFunc) httpsnoop.WriteFunc {
			return func(b []byte) (int, error) {
				if err := r.Context().Err(); err != nil {
					return 0, err
				}
				if !c.committed {
					c.Writer.WriteHeader(http.StatusOK)
				}
				if !bodyAllowed(c.status) {
					return 0, http.ErrBodyNotAllowed
				}
				if r.Method == http.MethodHead {
					return len(b), nil
				}
				return next(b)
			}
		},
		Flush: func(next httpsnoop.FlushFunc) httpsnoop.FlushFunc {
			return func() {
				if r.Context().Err() != nil {
					return
				}
				if !c.committed {
					c.Writer.WriteHeader(http.StatusOK)
				}
				next()
			}
		},
		FlushError: func(next httpsnoop.FlushErrorFunc) httpsnoop.FlushErrorFunc {
			return func() error {
				if err := r.Context().Err(); err != nil {
					return err
				}
				if !c.committed {
					c.Writer.WriteHeader(http.StatusOK)
				}
				return next()
			}
		},
		Hijack: func(next httpsnoop.HijackFunc) httpsnoop.HijackFunc {
			return func() (net.Conn, *bufio.ReadWriter, error) {
				conn, rw, err := next()
				if err == nil {
					c.committed = true
				}
				return conn, rw, err
			}
		},
		ReadFrom: func(_ httpsnoop.ReadFromFunc) httpsnoop.ReadFromFunc {
			return func(src io.Reader) (int64, error) {
				// Keep cancellation, HEAD and commitment tracking for io.Copy's fast path.
				return io.Copy(struct{ io.Writer }{c.Writer}, src)
			}
		},
	})
	return c
}

// Committed reports final headers, a flush, a write or successful hijacking.
func (c *Context) Committed() bool { return c.committed }

// Metadata returns immutable descriptor and authored action identity, if supplied.
func (c *Context) Metadata() (*Descriptor, string) { return c.options.Descriptor, c.options.ActionID }

func (c *Context) ready(status int) error {
	if c.committed || c.completed {
		return ErrCommitted
	}
	if status < 200 || status > 599 {
		return invalid("response status")
	}
	return c.Request.Context().Err()
}

// Render uses the configured application/Controller/action renderer.
func (c *Context) Render(status int, data any) error {
	return c.RenderWith(c.options.Renderer, status, data)
}

// RenderWith explicitly selects a renderer for this response only. Custom
// renderers may stream; failures after commitment are observable, never rewritten.
func (c *Context) RenderWith(renderer Renderer, status int, data any) error {
	if err := c.ready(status); err != nil {
		return err
	}
	if nilValue(renderer) {
		return ErrConfiguration
	}
	err := renderer.Render(c.Writer, c.Request, status, data)
	if err == nil {
		c.completed = true
	}
	return err
}

// JSON renders through JSONRenderer independently of the configured default.
func (c *Context) JSON(status int, data any) error { return c.RenderWith(JSONRenderer{}, status, data) }

// Text renders through TextRenderer; text must be a string.
func (c *Context) Text(status int, text string) error {
	return c.RenderWith(TextRenderer{}, status, text)
}

// NoContent commits an explicit final status without a response body.
func (c *Context) NoContent(status int) error {
	if err := c.ready(status); err != nil {
		return err
	}
	c.Writer.Header().Del("Content-Type")
	c.Writer.Header().Set("Content-Length", "0")
	c.Writer.WriteHeader(status)
	c.completed = true
	return nil
}

// Redirect uses native HTTP redirect behavior. The target is application-owned;
// validate untrusted return URLs against your application's redirect policy.
func (c *Context) Redirect(status int, target string) error {
	if err := c.ready(status); err != nil {
		return err
	}
	switch status {
	case 301, 302, 303, 307, 308:
	default:
		return invalid("redirect status")
	}
	http.Redirect(c.Writer, c.Request, target, status)
	c.completed = true
	return nil
}

func bodyAllowed(status int) bool {
	return status >= 200 && status != 204 && status != 205 && status != 304
}
