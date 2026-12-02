package router

import (
	"net/http"
	"strings"

	"github.com/gomnium/gomnium/router/internal/preflight"
)

func preparePreflight(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = preflight.Prepare(r)
		next.ServeHTTP(w, r)
	})
}

func dispatchPreflight(native http.Handler, w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		varyPreflight(w.Header())
	}
	if state := preflight.Of(r); state != nil {
		if len(r.Header.Values("Access-Control-Request-Method")) != 1 || (!validMethod(state.Method) || state.Method == "*") {
			http.Error(w, http.StatusText(400), 400)
			return
		}
		clone := r.WithContext(r.Context())
		clone.Method = state.Method
		native.ServeHTTP(w, clone)
		return
	}
	native.ServeHTTP(w, r)
}

func preflightTerminal(next http.Handler, enabled *bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if *enabled {
			if state := preflight.Of(r); state != nil {
				if !state.Allowed() {
					http.Error(w, http.StatusText(403), 403)
					return
				}
				state.Complete()
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func preflightNotFound(next http.Handler) http.Handler {
	if next == nil {
		next = http.NotFoundHandler()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if preflight.Of(r) != nil {
			http.NotFound(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func varyPreflight(header http.Header) {
	for _, wanted := range []string{"Origin", "Access-Control-Request-Method", "Access-Control-Request-Headers"} {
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
