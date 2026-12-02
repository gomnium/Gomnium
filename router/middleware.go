package router

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/felixge/httpsnoop"
	"github.com/gomnium/gomnium/router/internal/preflight"
)

// Middleware is standard net/http middleware. First registered wraps outermost.
// Inherited middleware is trusted infrastructure outside the Secure boundary;
// it must not independently serve protected data. Returned handlers must be
// nonnil. Middleware closures remain application-owned and concurrency-safe.
type Middleware func(http.Handler) http.Handler

func chain(h http.Handler, m []Middleware, preflightEnabled *bool) (http.Handler, error) {
	for i := len(m) - 1; i >= 0; i-- {
		h = m[i](h)
		if isNil(h) {
			return nil, ErrInvalidRoute
		}
		if capability, ok := h.(preflight.Capability); ok && capability.PreflightEnabled() {
			if preflightEnabled == nil {
				return nil, fmt.Errorf("%w: preflight middleware requires Router.Use or Group.Use", ErrInvalidRoute)
			}
			*preflightEnabled = true
		}
	}
	return h, nil
}

// Recovery optionally catches handler panics, records a safe event with an
// injected slog logger and aborts the HTTP response. It never appends a misleading
// 500 body to an already committed response, exposes no panic value/stack, and
// preserves http.ErrAbortHandler. Place it outside application middleware.
// net/http handles ErrAbortHandler by closing the connection/resetting the stream.
func Recovery(log *slog.Logger) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if p := recover(); p != nil {
					if p != http.ErrAbortHandler && log != nil {
						log.ErrorContext(r.Context(), "HTTP handler panic", "method", r.Method, "route_pattern", RoutePattern(r), "route_name", RouteName(r))
					}
					panic(http.ErrAbortHandler)
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// RequestLog logs only method, route_pattern, route_name, status, duration and
// response_bytes through an injected slog.Logger. Nil disables logging. Register
// globally or on a group. Global logging observes matched metadata after dispatch;
// unmatched paths, method errors, redirects and pre-match short circuits have
// empty route fields. httpsnoop preserves optional writer interfaces and
// Unwrap for ResponseController, streaming and upgrades. No headers, URL values,
// query strings, credentials, bodies or identities are recorded.
func RequestLog(log *slog.Logger) Middleware {
	return func(next http.Handler) http.Handler {
		if log == nil {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			info, _ := r.Context().Value(routeKey{}).(*Route)
			var state *routeLogState
			if info == nil {
				state, _ = r.Context().Value(routeLogKey{}).(*routeLogState)
				if state == nil {
					state = new(routeLogState)
					r = r.WithContext(context.WithValue(r.Context(), routeLogKey{}, state))
				}
			}
			metrics := httpsnoop.CaptureMetrics(next, w, r)
			if info == nil {
				info = state.route.Load()
			}
			pattern, name := "", ""
			if info != nil {
				pattern, name = info.Pattern, info.Name
			}
			log.InfoContext(r.Context(), "HTTP request", "method", r.Method, "route_pattern", pattern, "route_name", name, "status", metrics.Code, "duration", metrics.Duration, "response_bytes", metrics.Written)
		})
	}
}
