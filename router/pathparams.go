package router

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// OperationPath interprets a terminal wildcard as operation/key/value pairs.
// Use it only on a matched {name...} route. Native path parameters stay intact.
func OperationPath(name string) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, ok := wildcardSegments(r, name)
			if !ok || len(raw) == 0 {
				http.Error(w, "Invalid operation path", 400)
				return
			}
			operation, err := url.PathUnescape(raw[0])
			if err != nil || !parameterName.MatchString(operation) || !setPairs(r, raw[1:], name) {
				http.Error(w, "Invalid operation path", 400)
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), operationKey{}, operation)))
		})
	}
}

type operationKey struct{}

func PathOperation(r *http.Request) string {
	value, _ := r.Context().Value(operationKey{}).(string)
	return value
}

var parameterName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)

// Split before unescaping so an encoded slash in a value stays in that value.
func wildcardSegments(r *http.Request, name string) ([]string, bool) {
	pattern := RoutePattern(r)
	if pattern == "" {
		_, pattern, _ = strings.Cut(r.Pattern, " ")
		if pattern == "" {
			pattern = r.Pattern
		}
	}
	prefix, ok := strings.CutSuffix(pattern, "/{"+name+"...}")
	if !ok {
		return nil, false
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.EscapedPath(), "/"), "/")
	skip := strings.Count(prefix, "/")
	if len(parts) <= skip {
		return nil, false
	}
	return parts[skip:], true
}
func setPairs(r *http.Request, raw []string, reserved string) bool {
	if len(raw)%2 != 0 {
		return false
	}
	values := make(map[string]string, len(raw)/2)
	for i := 0; i < len(raw); i += 2 {
		key := raw[i]
		value, err := url.PathUnescape(raw[i+1])
		if !parameterName.MatchString(key) || key == reserved || r.PathValue(key) != "" || value == "" || err != nil {
			return false
		}
		if _, duplicate := values[key]; duplicate {
			return false
		}
		values[key] = value
	}
	for key, value := range values {
		r.SetPathValue(key, value)
	}
	return true
}

type operationRoutes struct {
	pattern  string
	handlers map[string]map[string]http.Handler
}

func (ops *operationRoutes) add(op, method string, h http.Handler) error {
	methods := ops.handlers[op]
	if methods == nil {
		methods = map[string]http.Handler{}
		ops.handlers[op] = methods
	}
	if methods[method] != nil {
		return ErrConflict
	}
	methods[method] = h
	return nil
}
func (ops *operationRoutes) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// The physical pattern belongs to the dispatcher; downstream metadata identifies
	// the selected logical binding so its endpoint grant and middleware still apply.
	prefix := strings.TrimSuffix(ops.pattern, "/{grid...}")
	parts := strings.Split(strings.TrimPrefix(r.URL.EscapedPath(), "/"), "/")
	skip := strings.Count(prefix, "/")
	if len(parts) <= skip {
		http.NotFound(w, r)
		return
	}
	tail := parts[skip:]
	op, err := url.PathUnescape(tail[0])
	methods := ops.handlers[op]
	if err != nil || methods == nil {
		http.NotFound(w, r)
		return
	}
	h := methods[r.Method]
	if h == nil && r.Method == "HEAD" {
		h = methods["GET"]
	}
	if h == nil {
		allowed := make([]string, 0, len(methods)+1)
		for m := range methods {
			allowed = append(allowed, m)
		}
		if methods["GET"] != nil && methods["HEAD"] == nil {
			allowed = append(allowed, "HEAD")
		}
		slices.Sort(allowed)
		w.Header().Set("Allow", strings.Join(allowed, ", "))
		http.Error(w, "Method not allowed", 405)
		return
	}
	if !setPairs(r, tail[1:], "grid") {
		http.Error(w, "Invalid operation path", 400)
		return
	}
	h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), operationKey{}, op)))
}
