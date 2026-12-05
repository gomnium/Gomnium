package router

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode"
)

// GroupOptions configures a group at creation. NamePrefix contains dot-separated
// components without leading/trailing dots. Tags append to inherited tags;
// Version replaces an inherited version when nonempty. Access zero inherits.
type GroupOptions struct {
	NamePrefix string
	Version    string
	Tags       []string
	Access     AccessPolicy
}

// RouteOptions configures one registration. Zero Access inherits its group.
// Name is optional; a nonempty name gains the group's dot-separated prefix.
// Middleware is inside the mandatory Secure guard. Tags append to group tags.
type RouteOptions struct {
	// PreviousPattern preserves existing endpoint grants when a secure route moves.
	// It is relative to the group and is never registered as a URL.
	PreviousPattern string
	// Operation groups a named logical binding behind Wildcard (relative to this group).
	// Its original method/path remains the stable permission identity.
	Operation         string
	Wildcard          string
	Grid              string   // Optional owning grid for role administration.
	Field             string   // Optional field modified by this endpoint.
	InitialPermission string   `json:"-"` // Optional grant source when the endpoint catalog is first initialized.
	Permissions       []string // Catalog metadata. Use the RBAC adapter to install the matching guard.
	Name              string
	Controller        string
	Description       string
	Access            AccessPolicy
	Tags              []string
	Middleware        []Middleware
}

// Group is a configuration scope owned by one router. Its prefix, name,
// metadata and resolved security policy are fixed at creation. Use adds inherited
// middleware until finalization, including to already registered descendants.
type Group struct {
	router     *Router
	parent     *Group
	prefix     string
	name       string
	version    string
	tags       []string
	access     AccessPolicy
	middleware []Middleware
}

// Group creates a child scope. Empty or "/" denotes the current prefix. Other
// prefixes start with / and have no trailing slash, wildcards, escapes, queries,
// repeated separators or dot segments. Route paths retain trailing slashes.
// At most one options value is accepted.
func (g *Group) Group(prefix string, options ...GroupOptions) (*Group, error) {
	r := g.router
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.frozen() {
		return nil, ErrFinalized
	}
	if len(options) > 1 {
		return nil, ErrInvalidRoute
	}
	var o GroupOptions
	if len(options) == 1 {
		o = options[0]
	}
	if err := validatePath(prefix, true); err != nil {
		return nil, err
	}
	access, err := resolveAccess(g.access, o.Access)
	if err != nil {
		return nil, err
	}
	if !validName(o.NamePrefix) {
		return nil, fmt.Errorf("%w: group name prefix", ErrInvalidRoute)
	}
	version := g.version
	if o.Version != "" {
		version = o.Version
	}
	return &Group{router: r, parent: g, prefix: join(g.prefix, prefix), name: joinName(g.name, o.NamePrefix), version: version, tags: append(slices.Clone(g.tags), o.Tags...), access: access}, nil
}

// SecureGroup creates a Secure child. Public exceptions within Secure groups
// are rejected; register authentication endpoints in a separate Public scope.
func (g *Group) SecureGroup(prefix string, options ...GroupOptions) (*Group, error) {
	if len(options) > 1 {
		return nil, ErrInvalidRoute
	}
	var o GroupOptions
	if len(options) == 1 {
		o = options[0]
	}
	if o.Access == Public {
		return nil, ErrSecurity
	}
	o.Access = Secure
	return g.Group(prefix, o)
}

// Use appends middleware in wrapping order (first is outermost). Nil middleware
// is rejected atomically. A scope's middleware applies only to descendants.
func (g *Group) Use(middleware ...Middleware) error {
	r := g.router
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.frozen() {
		return ErrFinalized
	}
	for _, mw := range middleware {
		if mw == nil {
			return fmt.Errorf("%w: nil middleware", ErrInvalidRoute)
		}
	}
	g.middleware = append(g.middleware, middleware...)
	return nil
}

// FullName returns the name Handle would register, including group prefixes.
// An empty name stays unnamed. A nil group denotes the router root.
func (g *Group) FullName(name string) string {
	if name == "" || g == nil {
		return name
	}
	return joinName(g.name, name)
}

// Handle registers one method and path with inherited configuration. Empty path
// denotes the exact group prefix (root becomes /); "/" retains a subtree slash.
// Methods must be uppercase HTTP tokens. TRACE and CONNECT are always rejected.
// Duplicate method/path and names fail immediately; provider pattern validity
// and precedence conflicts are checked atomically by Finalize.
func (g *Group) Handle(method, path string, h http.Handler, options ...RouteOptions) error {
	r := g.router
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.frozen() {
		return ErrFinalized
	}
	if len(options) > 1 || isNil(h) || !validMethod(method) {
		return ErrInvalidRoute
	}
	if err := validatePath(path, false); err != nil {
		return err
	}
	var o RouteOptions
	if len(options) == 1 {
		o = options[0]
	}
	access, err := resolveAccess(g.access, o.Access)
	if err != nil {
		return err
	}
	if !validName(o.Name) {
		return fmt.Errorf("%w: route name", ErrInvalidRoute)
	}
	for _, mw := range o.Middleware {
		if mw == nil {
			return fmt.Errorf("%w: nil middleware", ErrInvalidRoute)
		}
	}
	pattern := joinRoute(g.prefix, path)
	name := g.FullName(o.Name)
	key := method + " " + pattern
	if _, ok := r.patterns[key]; ok {
		return fmt.Errorf("%w: %s", ErrConflict, key)
	}
	if name != "" {
		if _, ok := r.names[name]; ok {
			return fmt.Errorf("%w: duplicate name %q", ErrConflict, name)
		}
	}
	// Explicit HEAD must not downgrade the security of GET's implicit HEAD.
	other := ""
	if method == "HEAD" && access == Public {
		other = "GET"
	}
	if method == "GET" && access == Secure {
		other = "HEAD"
	}
	if other != "" {
		for _, existing := range r.routes {
			if existing.info.Method != other || existing.info.Access == access {
				continue
			}
			overlap, err := pathsOverlap(existing.info.Pattern, pattern)
			if err != nil {
				return err
			}
			if overlap {
				return fmt.Errorf("%w: Public HEAD overlaps Secure GET: %q and %q", ErrSecurity, existing.info.Pattern, pattern)
			}
		}
	}

	wildcard := ""
	if o.Wildcard != "" || o.Operation != "" {
		if !parameterName.MatchString(o.Operation) || !strings.HasSuffix(o.Wildcard, "/{grid...}") || validatePath(o.Wildcard, false) != nil || access != Secure {
			return ErrInvalidRoute
		}
		wildcard = joinRoute(g.prefix, o.Wildcard)
	}
	info := Route{InitialPermission: o.InitialPermission, Provider: r.applicationProvider, Operation: o.Operation, Wildcard: wildcard, Grid: o.Grid, Field: o.Field, Permissions: slices.Clone(o.Permissions), Method: method, Pattern: pattern, Name: name, Controller: o.Controller, Description: o.Description, Access: access, Group: g.prefix, Version: g.version, Tags: append(slices.Clone(g.tags), o.Tags...)}
	if o.PreviousPattern != "" {
		if access != Secure || validatePath(o.PreviousPattern, false) != nil {
			return ErrInvalidRoute
		}
		info.permissionPattern = joinRoute(g.prefix, o.PreviousPattern)
	}
	if access == Secure {
		for _, existing := range r.routes {
			if existing.info.Access == Secure && existing.info.Method == method && (existing.info.permissionPattern != "" || info.permissionPattern != "") && existing.info.EndpointPermission() == info.EndpointPermission() {
				return fmt.Errorf("%w: duplicate endpoint grant for %s", ErrConflict, pattern)
			}
		}
	}
	if name != "" {
		r.names[name] = len(r.routes)
	}
	r.patterns[key] = len(r.routes)
	r.routes = append(r.routes, registration{info: info, handler: h, middleware: slices.Clone(o.Middleware), group: g})
	return nil
}

// AddPublicRoute explicitly registers a Public route; Secure parents reject it.
func (g *Group) AddPublicRoute(method, path string, h http.Handler, o RouteOptions) error {
	o.Access = Public
	return g.Handle(method, path, h, o)
}

// AddSecureRoute explicitly registers a Secure route.
func (g *Group) AddSecureRoute(method, path string, h http.Handler, o RouteOptions) error {
	o.Access = Secure
	return g.Handle(method, path, h, o)
}

// GET registers GET (also HEAD unless an explicit HEAD registration wins).
func (g *Group) GET(p string, h http.Handler, o ...RouteOptions) error {
	return g.Handle(http.MethodGet, p, h, o...)
}

// POST registers POST.
func (g *Group) POST(p string, h http.Handler, o ...RouteOptions) error {
	return g.Handle(http.MethodPost, p, h, o...)
}

// PUT registers PUT.
func (g *Group) PUT(p string, h http.Handler, o ...RouteOptions) error {
	return g.Handle(http.MethodPut, p, h, o...)
}

// PATCH registers PATCH.
func (g *Group) PATCH(p string, h http.Handler, o ...RouteOptions) error {
	return g.Handle(http.MethodPatch, p, h, o...)
}

// DELETE registers DELETE.
func (g *Group) DELETE(p string, h http.Handler, o ...RouteOptions) error {
	return g.Handle(http.MethodDelete, p, h, o...)
}

// HEAD registers explicit HEAD.
func (g *Group) HEAD(p string, h http.Handler, o ...RouteOptions) error {
	return g.Handle(http.MethodHead, p, h, o...)
}

// OPTIONS registers explicit OPTIONS; no CORS permissions are generated.
func (g *Group) OPTIONS(p string, h http.Handler, o ...RouteOptions) error {
	return g.Handle(http.MethodOptions, p, h, o...)
}

func resolveAccess(parent, child AccessPolicy) (AccessPolicy, error) {
	if child == Inherit {
		return parent, nil
	}
	if child != Public && child != Secure || parent == Secure && child == Public {
		return 0, ErrSecurity
	}
	return child, nil
}
func join(prefix, path string) string {
	if path == "/" {
		path = ""
	}
	return prefix + path
}
func joinRoute(prefix, path string) string {
	p := prefix + path
	if p == "" {
		return "/"
	}
	return p
}
func joinName(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	return a + "." + b
}
func validName(s string) bool {
	if strings.HasPrefix(s, ".") || strings.HasSuffix(s, ".") || strings.Contains(s, "..") {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}
func validMethod(s string) bool {
	if s == "" || s == "TRACE" || s == "CONNECT" {
		return false
	}
	for _, c := range s {
		if !(c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("!#$%&'*+-.^_`|~", c)) {
			return false
		}
	}
	return true
}
func validatePath(p string, group bool) error {
	bad := p != "" && !strings.HasPrefix(p, "/") || strings.ContainsAny(p, "?#\\") || strings.Contains(p, "//")
	if group {
		bad = bad || strings.ContainsAny(p, "{}%") || len(p) > 1 && strings.HasSuffix(p, "/")
	}
	for _, c := range p {
		if unicode.IsSpace(c) || unicode.IsControl(c) {
			bad = true
		}
	}
	for _, s := range strings.Split(p, "/") {
		unescaped, err := url.PathUnescape(s)
		if err != nil || unescaped == "." || unescaped == ".." {
			bad = true
		}
	}
	if bad {
		return fmt.Errorf("%w: malformed path or group prefix", ErrInvalidRoute)
	}
	return nil
}

// Group creates a root-level group; see Group.Group for prefix rules.
func (r *Router) Group(prefix string, o ...GroupOptions) (*Group, error) {
	return r.root.Group(prefix, o...)
}

// SecureGroup creates a root-level Secure group.
func (r *Router) SecureGroup(prefix string, o ...GroupOptions) (*Group, error) {
	return r.root.SecureGroup(prefix, o...)
}

// Use configures middleware wrapping every request, including errors and redirects.
func (r *Router) Use(m ...Middleware) error { return r.root.Use(m...) }

// Handle registers a root-level route with Public as the default access policy.
func (r *Router) Handle(m, p string, h http.Handler, o ...RouteOptions) error {
	return r.root.Handle(m, p, h, o...)
}

// AddPublicRoute explicitly registers a root-level Public route.
func (r *Router) AddPublicRoute(m, p string, h http.Handler, o RouteOptions) error {
	return r.root.AddPublicRoute(m, p, h, o)
}

// AddSecureRoute explicitly registers a root-level Secure route.
func (r *Router) AddSecureRoute(m, p string, h http.Handler, o RouteOptions) error {
	return r.root.AddSecureRoute(m, p, h, o)
}

// GET registers GET at the root scope.
func (r *Router) GET(p string, h http.Handler, o ...RouteOptions) error {
	return r.root.GET(p, h, o...)
}

// POST registers POST at the root scope.
func (r *Router) POST(p string, h http.Handler, o ...RouteOptions) error {
	return r.root.POST(p, h, o...)
}

// PUT registers PUT at the root scope.
func (r *Router) PUT(p string, h http.Handler, o ...RouteOptions) error {
	return r.root.PUT(p, h, o...)
}

// PATCH registers PATCH at the root scope.
func (r *Router) PATCH(p string, h http.Handler, o ...RouteOptions) error {
	return r.root.PATCH(p, h, o...)
}

// DELETE registers DELETE at the root scope.
func (r *Router) DELETE(p string, h http.Handler, o ...RouteOptions) error {
	return r.root.DELETE(p, h, o...)
}

// HEAD registers HEAD at the root scope.
func (r *Router) HEAD(p string, h http.Handler, o ...RouteOptions) error {
	return r.root.HEAD(p, h, o...)
}

// OPTIONS registers OPTIONS at the root scope.
func (r *Router) OPTIONS(p string, h http.Handler, o ...RouteOptions) error {
	return r.root.OPTIONS(p, h, o...)
}

// pathsOverlap asks native ServeMux registration to compare path sets. Equal or
// intersecting incomparable paths conflict with identical methods. For strict
// subsets, assigning HEAD (narrower than GET) to the broader path creates a native
// specificity conflict. Trying both assignments covers either subset direction.
// Disjoint paths never conflict. These temporary probes run only at registration;
// no request is dispatched and no pattern parser or matching engine is copied.
func pathsOverlap(a, b string) (bool, error) {
	for _, p := range []string{a, b} {
		if err := probePatterns("GET " + p); err != nil {
			return false, fmt.Errorf("%w: %v", ErrInvalidRoute, err)
		}
	}
	for _, methods := range [][2]string{{"GET", "GET"}, {"GET", "HEAD"}, {"HEAD", "GET"}} {
		if probePatterns(methods[0]+" "+a, methods[1]+" "+b) != nil {
			return true, nil
		}
	}
	return false, nil
}

// Recover only native Handle configuration panics; no application code executes.
func probePatterns(patterns ...string) (err error) {
	mux := http.NewServeMux()
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("%v", p)
		}
	}()
	for _, p := range patterns {
		mux.Handle(p, http.NotFoundHandler())
	}
	return nil
}
