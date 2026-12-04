// Package stdlib implements and registers Router's native net/http.ServeMux provider.
package stdlib

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/gomnium/gomnium/router"
)

// Name is the canonical registration name.
const Name = "stdlib"

// Options is reserved for native provider configuration. Its zero value is valid.
// Dynamic maps are deliberately unsupported; use typed Options.
type Options struct{}

type provider struct{}

func init() { router.MustRegister(Name, New, nil) }

// New constructs an independent compiler; it starts no server or worker.
func New(Options) (router.Provider, error) { return &provider{}, nil }

// Compile builds a fresh ServeMux. Only panics raised by ServeMux.Handle's
// pattern registration are converted to errors. Application handlers and
// middleware are never invoked inside that recovery boundary.
func (*provider) Compile(routes []router.Definition, notFound http.Handler) (http.Handler, error) {
	mux := http.NewServeMux()
	for _, route := range routes {
		if route.Handler == nil {
			return nil, router.ErrInvalidRoute
		}
		if err := register(mux, route); err != nil {
			return nil, err
		}
	}
	if notFound == nil {
		// The default path needs exactly one native match. ServeHTTP owns all
		// wildcard extraction, method errors and canonical redirects. Keep the
		// mutable mux private so finalized tables cannot be extended by callers.
		return http.HandlerFunc(mux.ServeHTTP), nil
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, pattern := mux.Handler(r)
		if pattern == "" {
			h.ServeHTTP(&unmatchedWriter{ResponseWriter: w, request: r, notFound: notFound}, r)
			return
		}
		// ServeHTTP populates native PathValue; invoking Handler's result directly
		// would omit wildcard values. Matching and redirects remain native.
		mux.ServeHTTP(w, r)
	}), nil
}

func register(mux *http.ServeMux, route router.Definition) (err error) {
	defer func() {
		if p := recover(); p != nil {
			cause := router.ErrInvalidRoute
			if strings.Contains(fmt.Sprint(p), "conflicts with pattern") {
				cause = router.ErrConflict
			}
			err = fmt.Errorf("%w: %s %s: %v", cause, route.Method, route.Pattern, p)
		}
	}()
	if route.Method == "" && !route.MultiMethod {
		return fmt.Errorf("%w: method required", router.ErrInvalidRoute)
	}
	if route.MultiMethod {
		mux.Handle(route.Pattern, route.Handler)
	} else {
		mux.Handle(route.Method+" "+route.Pattern, route.Handler)
	}
	return nil
}

// This wrapper is used only for native unmatched/error/redirect handlers, never
// application responses; optional ResponseWriter capabilities are irrelevant.
type unmatchedWriter struct {
	http.ResponseWriter
	request  *http.Request
	notFound http.Handler
	replaced bool
}

func (w *unmatchedWriter) WriteHeader(status int) {
	if status == 404 {
		w.replaced = true
		w.Header().Del("Content-Type")
		w.Header().Del("X-Content-Type-Options")
		w.notFound.ServeHTTP(w.ResponseWriter, w.request)
		return
	}
	w.ResponseWriter.WriteHeader(status)
}
func (w *unmatchedWriter) Write(p []byte) (int, error) {
	if w.replaced {
		return len(p), nil
	}
	return w.ResponseWriter.Write(p)
}
