// Package cors provides optional, route-aware CORS middleware for Gomnium Router.
// It is independent of authentication, authorization and the matching provider.
package cors

import (
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gomnium/gomnium/router"
)

// ErrInvalidOptions identifies invalid CORS configuration. Diagnostics name the
// field, without printing configured origins or sensitive values.
var ErrInvalidOptions = errors.New("cors: invalid options")

// Options is copied and validated by New. Empty origins deny all cross-origin
// requests. Empty methods default to GET and HEAD. Empty header lists grant none.
// MaxAge defaults to zero (omit), must be whole seconds, and may not exceed 24h.
// Origins are exact HTTP(S) scheme/host/port tuples; a sole * is explicit opt-in
// without credentials. Header wildcards, opaque null and origin patterns are
// unsupported. Requests without Origin retain ordinary HTTP behavior.
type Options struct {
	AllowedOrigins   []string
	AllowedMethods   []string
	AllowedHeaders   []string
	ExposedHeaders   []string
	AllowCredentials bool
	MaxAge           time.Duration
}

type policy struct {
	origins     map[string]bool
	wildcard    bool
	methods     map[string]bool
	headers     map[string]bool
	exposed     []string
	credentials bool
	maxAge      time.Duration
}

// New returns standard middleware for Router.Use or Group.Use. Configuration
// starts no workers and accesses no network/filesystem. The returned value may
// be shared by independent routers. RouteOptions.Middleware is too late for CORS
// preflight and is rejected by Finalize. Outside Gomnium Router genuine
// preflights fail closed because registered route existence cannot be verified.
func New(o Options) (router.Middleware, error) {
	p := &policy{origins: map[string]bool{}, methods: map[string]bool{}, headers: map[string]bool{}, credentials: o.AllowCredentials, maxAge: o.MaxAge}
	if o.MaxAge < 0 || o.MaxAge > 24*time.Hour || o.MaxAge%time.Second != 0 {
		return nil, invalid("MaxAge")
	}
	for _, origin := range o.AllowedOrigins {
		if origin == "*" {
			if o.AllowCredentials || len(o.AllowedOrigins) != 1 {
				return nil, invalid("AllowedOrigins/AllowCredentials")
			}
			p.wildcard = true
			continue
		}
		canonical, ok := parseOrigin(origin)
		if !ok {
			return nil, invalid("AllowedOrigins")
		}
		p.origins[canonical] = true
	}
	methods := o.AllowedMethods
	if len(methods) == 0 {
		methods = []string{"GET", "HEAD"}
	}
	for _, method := range methods {
		if !validMethod(method) {
			return nil, invalid("AllowedMethods")
		}
		p.methods[method] = true
	}
	for _, header := range o.AllowedHeaders {
		if !validHeader(header) {
			return nil, invalid("AllowedHeaders")
		}
		p.headers[http.CanonicalHeaderKey(header)] = true
	}
	for _, header := range o.ExposedHeaders {
		if !validHeader(header) || strings.EqualFold(header, "Set-Cookie") || strings.EqualFold(header, "Set-Cookie2") {
			return nil, invalid("ExposedHeaders")
		}
		p.exposed = append(p.exposed, http.CanonicalHeaderKey(header))
	}
	slices.Sort(p.exposed)
	p.exposed = slices.Compact(p.exposed)
	return func(next http.Handler) http.Handler { return &handler{next: next, policy: p} }, nil
}
func invalid(field string) error    { return fmt.Errorf("%w: %s", ErrInvalidOptions, field) }
func validHeader(value string) bool { return value != "*" && token(value) }
func validMethod(value string) bool {
	return token(value) && value != "*" && value != "TRACE" && value != "CONNECT" && value == strings.ToUpper(value)
}
func token(value string) bool {
	if value == "" {
		return false
	}
	for _, c := range value {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("!#$%&'*+-.^_`|~", c)) {
			return false
		}
	}
	return true
}
func parseOrigin(value string) (string, bool) {
	if value == "" || strings.ContainsAny(value, "?#\\") {
		return "", false
	}
	u, err := url.Parse(value)
	if err != nil || u.User != nil || u.Host == "" || u.Path != "" || u.Opaque != "" || u.Scheme != "http" && u.Scheme != "https" {
		return "", false
	}
	host := u.Hostname()
	if strings.Contains(u.Host, "[") {
		if _, err := netip.ParseAddr(host); err != nil || strings.Contains(host, "%") {
			return "", false
		}
	} else {
		dns := strings.TrimSuffix(host, ".")
		if len(dns) == 0 || len(dns) > 253 {
			return "", false
		}
		for _, label := range strings.Split(dns, ".") {
			if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
				return "", false
			}
			for _, c := range label {
				if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
					return "", false
				}
			}
		}
	}
	if strings.HasSuffix(u.Host, ":") {
		return "", false
	}
	if port := u.Port(); port != "" {
		number, err := strconv.Atoi(port)
		if err != nil || number < 1 || number > 65535 {
			return "", false
		}
	}
	return u.Scheme + "://" + strings.ToLower(u.Host), true
}
