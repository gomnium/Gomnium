package controller

import (
	"errors"
	"net/http"
	"regexp"
)

// HTTPError separates safe authored client information from a private cause.
// Message and MessageKey must be application-controlled, never raw error text.
// Invalid status/code configurations are treated as unexpected server errors.
// A MessageKey requires configured Locale and successful translation; failures
// become safe 500 responses and are reported through OnError.
type HTTPError struct {
	Status     int
	Code       string
	Message    string
	MessageKey string
	Cause      error
}

func (e *HTTPError) Error() string {
	if e == nil {
		return "controller: HTTP error"
	}
	return "controller: " + http.StatusText(e.Status)
}
func (e *HTTPError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// Problem contains only safe response data. ErrorHandler never receives a raw
// internal error. JSON is the default error format regardless of success format.
type Problem struct {
	Status  int    `json:"status"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// ErrorHandler renders a safe Problem, for example through Context.RenderWith.
// It runs only before commitment. Errors invoke a safe JSON fallback only if
// still uncommitted. It must not panic or expose private application state.
type ErrorHandler func(*Context, Problem) error

var codePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

func internalProblem() Problem                        { return Problem{500, "internal_error", http.StatusText(500)} }
func defaultErrorHandler(c *Context, p Problem) error { return c.JSON(p.Status, p) }
func (c *Context) observe(err error) {
	if c.options.OnError != nil {
		c.options.OnError(c.Request, err)
	}
}
func (c *Context) handleError(err error) {
	if err == nil {
		return
	}
	c.observe(err)
	if c.committed || c.Request.Context().Err() != nil {
		return
	}
	p := internalProblem()
	var exposed *HTTPError
	if errors.As(err, &exposed) && exposed != nil && exposed.Status >= 400 && exposed.Status <= 599 && codePattern.MatchString(exposed.Code) {
		p = Problem{exposed.Status, exposed.Code, exposed.Message}
		if p.Message == "" {
			p.Message = http.StatusText(p.Status)
		}
		if exposed.MessageKey != "" {
			message, translateErr := c.Translate(exposed.MessageKey, nil)
			if translateErr != nil {
				c.observe(translateErr)
				p = internalProblem()
			} else {
				p.Message = message
			}
		}
	}
	// An uncommitted renderer may have staged representation headers. Keep
	// middleware/security headers, but don't mislabel the error representation.
	for _, header := range []string{"Content-Type", "Content-Length", "Content-Encoding", "Content-Range", "Content-Disposition", "Location", "Transfer-Encoding"} {
		c.Writer.Header().Del(header)
	}
	c.Writer.Header().Set("Cache-Control", "no-store")
	c.completed = false
	if err = c.options.ErrorHandler(c, p); err != nil {
		c.observe(err)
		if !c.committed && c.Request.Context().Err() == nil {
			c.completed = false
			// Custom handlers have the same staged-header cleanup as success renderers.
			for _, header := range []string{"Content-Type", "Content-Length", "Content-Encoding", "Content-Range", "Content-Disposition", "Location", "Transfer-Encoding"} {
				c.Writer.Header().Del(header)
			}
			if fallbackErr := defaultErrorHandler(c, internalProblem()); fallbackErr != nil {
				c.observe(fallbackErr)
			}
		}
	}
}
