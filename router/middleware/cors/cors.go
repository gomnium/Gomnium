package cors

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/felixge/httpsnoop"
	"github.com/gomnium/gomnium/router/internal/preflight"
)

type handler struct {
	next   http.Handler
	policy *policy
}

// PreflightEnabled opts this standard middleware into Router's native path and
// requested-method dispatch. It does not grant authentication or authorization.
func (*handler) PreflightEnabled() bool { return true }

type stateKey struct{}
type responsePolicy struct {
	origin      string
	wildcard    bool
	credentials bool
	exposed     []string
	maxAge      time.Duration
	preflight   bool
	method      string
	headers     []string
	denied      bool
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	vary(w.Header(), "Origin")
	origin := r.Header.Get("Origin")
	isPreflight := r.Method == http.MethodOptions && origin != "" && r.Header.Get("Access-Control-Request-Method") != ""
	if r.Method == http.MethodOptions {
		vary(w.Header(), "Access-Control-Request-Method", "Access-Control-Request-Headers")
	}
	// Missing Origin and ordinary OPTIONS retain normal HTTP routing, including
	// explicit OPTIONS handlers and native 405/Allow. They do not receive a grant.
	if origin == "" || r.Method == http.MethodOptions && !isPreflight {
		wrapped, finish := responseWriter(w, r, &responsePolicy{denied: true})
		h.next.ServeHTTP(wrapped, r)
		finish()
		return
	}
	canonical, valid := parseOrigin(origin)
	if !valid || len(r.Header.Values("Origin")) != 1 {
		reject(w, r, 400)
		return
	}
	method := r.Method
	var headers []string
	if isPreflight {
		method = r.Header.Get("Access-Control-Request-Method")
		if len(r.Header.Values("Access-Control-Request-Method")) != 1 || !validMethod(method) {
			reject(w, r, 400)
			return
		}
		var ok bool
		headers, ok = requestHeaders(r.Header.Values("Access-Control-Request-Headers"))
		if !ok {
			reject(w, r, 400)
			return
		}
	}
	if !h.policy.wildcard && !h.policy.origins[canonical] || !h.policy.methods[method] {
		reject(w, r, 403)
		return
	}
	for _, header := range headers {
		if !h.policy.headers[header] {
			reject(w, r, 403)
			return
		}
	}
	state, _ := r.Context().Value(stateKey{}).(*responsePolicy)
	owner := state == nil
	if owner {
		state = &responsePolicy{origin: origin, wildcard: h.policy.wildcard, credentials: h.policy.credentials, exposed: h.policy.exposed, maxAge: h.policy.maxAge, preflight: isPreflight, method: method, headers: headers}
		r = r.WithContext(context.WithValue(r.Context(), stateKey{}, state))
	} else {
		if state.origin != origin || state.preflight != isPreflight || state.method != method || !slices.Equal(state.headers, headers) {
			reject(w, r, 400)
			return
		}
		state.wildcard = state.wildcard && h.policy.wildcard
		state.credentials = state.credentials && h.policy.credentials
		state.maxAge = min(state.maxAge, h.policy.maxAge)
		intersection := make([]string, 0, len(state.exposed))
		for _, name := range state.exposed {
			if slices.Contains(h.policy.exposed, name) {
				intersection = append(intersection, name)
			}
		}
		state.exposed = intersection
	}
	if isPreflight {
		dispatch := preflight.Of(r)
		if dispatch == nil {
			reject(w, r, 403)
			return
		}
		if dispatch.Method != method {
			reject(w, r, 400)
			return
		}
		dispatch.Allow()
	}
	if owner {
		wrapped, finish := responseWriter(w, r, state)
		h.next.ServeHTTP(wrapped, r)
		finish()
	} else {
		h.next.ServeHTTP(w, r)
	}
}

func reject(w http.ResponseWriter, r *http.Request, status int) {
	if state, _ := r.Context().Value(stateKey{}).(*responsePolicy); state != nil {
		state.denied = true
	}
	clearHeaders(w.Header())
	http.Error(w, http.StatusText(status), status)
}

func requestHeaders(lines []string) ([]string, bool) {
	value := strings.Join(lines, ",")
	if strings.TrimSpace(value) == "" {
		return nil, true
	}
	headers := make([]string, 0)
	for _, name := range strings.Split(value, ",") {
		name = strings.TrimSpace(name)
		if !validHeader(name) {
			return nil, false
		}
		headers = append(headers, http.CanonicalHeaderKey(name))
	}
	slices.Sort(headers)
	return slices.Compact(headers), true
}
func clearHeaders(h http.Header) {
	for name := range h {
		if strings.HasPrefix(strings.ToLower(name), "access-control-") {
			delete(h, name)
		}
	}
}
func vary(header http.Header, names ...string) {
	for _, wanted := range names {
		found := false
		for _, line := range header.Values("Vary") {
			for _, value := range strings.Split(line, ",") {
				if strings.EqualFold(strings.TrimSpace(value), wanted) || strings.TrimSpace(value) == "*" {
					found = true
				}
			}
		}
		if !found {
			header.Add("Vary", wanted)
		}
	}
}

// Wrap only once across inherited policies. httpsnoop preserves optional writer
// capabilities and ResponseController unwrapping. Policies merge before the
// first final header/body/flush; application code runs only after validation.
func responseWriter(w http.ResponseWriter, r *http.Request, state *responsePolicy) (http.ResponseWriter, func()) {
	committed := false
	apply := func(status int) int {
		if status >= 100 && status < 200 && status != 101 {
			return status
		}
		if committed {
			return status
		}
		committed = true
		clearHeaders(w.Header())
		vary(w.Header(), "Origin")
		if state.preflight {
			vary(w.Header(), "Access-Control-Request-Method", "Access-Control-Request-Headers")
		}
		if state.denied {
			return status
		}
		if state.preflight {
			dispatch := preflight.Of(r)
			matched := dispatch != nil && dispatch.Completed()
			if status != http.StatusNoContent || !matched {
				if status >= 200 && status < 300 {
					w.Header().Del("Content-Length")
					return http.StatusForbidden
				}
				return status
			}
		}
		origin := state.origin
		if state.wildcard {
			origin = "*"
		}
		w.Header().Set("Access-Control-Allow-Origin", origin)
		if state.credentials {
			w.Header().Set("Access-Control-Allow-Credentials", "true")
		}
		if state.preflight {
			w.Header().Set("Access-Control-Allow-Methods", state.method)
			if len(state.headers) > 0 {
				w.Header().Set("Access-Control-Allow-Headers", strings.Join(state.headers, ", "))
			}
			if state.maxAge > 0 {
				w.Header().Set("Access-Control-Max-Age", strconv.FormatInt(int64(state.maxAge/time.Second), 10))
			}
		} else if len(state.exposed) > 0 {
			w.Header().Set("Access-Control-Expose-Headers", strings.Join(state.exposed, ", "))
		}
		return status
	}
	implicit := func() {
		if !committed {
			status := apply(200)
			if status != 200 {
				w.WriteHeader(status)
			}
		}
	}
	wrapped := httpsnoop.Wrap(w, httpsnoop.Hooks{
		WriteHeader: func(next httpsnoop.WriteHeaderFunc) httpsnoop.WriteHeaderFunc {
			return func(status int) { next(apply(status)) }
		},
		Write: func(next httpsnoop.WriteFunc) httpsnoop.WriteFunc {
			return func(p []byte) (int, error) { implicit(); return next(p) }
		},
		WriteString: func(next httpsnoop.WriteStringFunc) httpsnoop.WriteStringFunc {
			return func(s string) (int, error) { implicit(); return next(s) }
		},
		ReadFrom: func(next httpsnoop.ReadFromFunc) httpsnoop.ReadFromFunc {
			return func(src io.Reader) (int64, error) { implicit(); return next(src) }
		},
		Flush: func(next httpsnoop.FlushFunc) httpsnoop.FlushFunc { return func() { implicit(); next() } },
	})
	return wrapped, implicit
}
