package server

import (
	"context"
	"database/sql"
	"errors"
	"github.com/gomnium/gomnium/database/postgres"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"os"
	"os/signal"
	"reflect"
	"slices"
	"sync"
	"syscall"

	"github.com/gomnium/gomnium/application"
	"github.com/gomnium/gomnium/auth/middleware/authentication"
	"github.com/gomnium/gomnium/cache"
	"github.com/gomnium/gomnium/controller"
	"github.com/gomnium/gomnium/grid"
	"github.com/gomnium/gomnium/locale"
	"github.com/gomnium/gomnium/mailer"
	"github.com/gomnium/gomnium/router"
	"github.com/gomnium/gomnium/router/stdlib"
	"github.com/gomnium/gomnium/scheduler"
)

var (
	ErrConfiguration = errors.New("server: invalid configuration")
	ErrState         = errors.New("server: invalid lifecycle state")
	ErrDependency    = errors.New("server: dependency unavailable")
)

// Error exposes a safe stage while preserving its private cause for errors.Is/As.
// Do not format Unwrap results into public responses or logs.
type Error struct {
	Stage string
	cause error
}

func (e *Error) Error() string { return "server: " + e.Stage + " failed" }
func (e *Error) Unwrap() error { return e.cause }
func failure(stage string, err error) error {
	if err == nil {
		return nil
	}
	return &Error{stage, err}
}

type State string

const (
	Created     State = "created"
	Initialized State = "initialized"
	Starting    State = "starting"
	Running     State = "running"
	Stopping    State = "stopping"
	Stopped     State = "stopped"
	Failed      State = "failed"
)

// Component is an explicit application lifecycle registration, not a dependency
// container. Init runs during Server.Init, Start after routing freezes, and Stop
// in reverse order. Stop must tolerate partial Init/Start failure. Callbacks must
// honor context and must not call lifecycle methods on their own Server.
// Registering Stop explicitly authorizes cleanup; borrowed services need no hook.
type Component struct {
	Name  string
	Init  func(context.Context, *Server) error
	Start func(context.Context) error
	Stop  func(context.Context) error
}

// Check is a bounded, concurrency-safe readiness probe. It must honor context;
// errors produce a generic 503, never private diagnostics.
type Check func(context.Context) error
type DatabaseResource struct {
	DB    *sql.DB
	Owned bool
}
type CacheResource struct {
	Cache *cache.Manager
	Owned bool
}

type Options struct {
	Config       Config
	Router       *router.Router
	Logger       *slog.Logger
	Databases    map[string]DatabaseResource
	Caches       map[string]CacheResource
	Scheduler    scheduler.Provider
	OwnScheduler bool
	Mailer       *mailer.Mailer
	Auth         *authentication.Adapter
	Locale       *locale.Translator
	// Listener transfers listener ownership to Server on successful New. TLS
	// listeners work here too; applications own certificates and TLS policy.
	Listener net.Listener
	// Middleware wraps the finalized handler, first outermost. Use for SCS
	// session loading. Route/group middleware belongs on Router itself.
	Middleware []router.Middleware
	Components []Component
	Checks     []Check
	// Output defaults to stdout for startup banner. Logging uses Logger or an
	// independent Gomnium slog provider. Writers remain application-owned.
	Output    io.Writer
	LogOutput io.Writer
	// SPAFS snapshots an explicitly trusted fs.FS through Router.SetSPAFallback.
	// Configure either this source or Config.HTTP.SPA.Directory, never both.
	SPAFS fs.FS
	// BannerFS is an application-owned trusted resource filesystem for Logo.File.
	// Init snapshots only that file; it never closes or retains open FS resources.
	BannerFS fs.FS
}

// Server must be constructed with New and never copied. Lifecycle operations
// serialize; concurrent Init/Start return ErrState. Shutdown can cancel and wait
// for setup, bounded by its caller's context. Route/job setup is application-
// serialized between Init and Start. Inspection and public JSON updates are safe
// concurrently with serving. Infrastructure accessors return borrowed references.
type Server struct {
	localeMetadata    locale.Metadata
	fieldRequirements grid.RequirementResolver
	applications      *application.Registry
	installedGrids    []*grid.Grid
	c                 Config
	o                 Options
	router            *router.Router
	log               *slog.Logger
	mu                sync.RWMutex
	state             State
	gate              chan struct{}
	opCancel          context.CancelFunc
	shutdownRequested bool
	http              *http.Server
	listener          net.Listener
	address           string
	serveDone         chan struct{}
	serveErr          error
	serveStarted      bool
	serveAlive        bool
	stopErr           error
	cleanup           []func(context.Context) error
	stops             []func(context.Context) error
	bindings          *controller.Bindings
	slowQueries       map[string]*postgres.SlowQueryLog
	dbs               map[string]*sql.DB
	caches            map[string]*cache.Manager
	scheduler         scheduler.Provider
	mailer            *mailer.Mailer
	checks            []Check
	public            []byte
	logoText          string
}

// New validates and snapshots configuration without I/O or workers. An injected
// Router remains configurable and is finalized by Start; its owner must not serve
// it independently or mutate it concurrently with setup.
func New(o Options) (*Server, error) {
	if err := o.Config.Validate(); err != nil {
		return nil, err
	}
	c, err := snapshot(o.Config)
	if err != nil {
		return nil, err
	}
	o.Config = Config{}
	o.Databases = cloneMap(o.Databases)
	o.Caches = cloneMap(o.Caches)
	o.Components = append([]Component(nil), o.Components...)
	o.Middleware = append([]router.Middleware(nil), o.Middleware...)
	o.Checks = append([]Check(nil), o.Checks...)
	if err = validateOptions(c, o); err != nil {
		return nil, err
	}
	r := o.Router
	if r == nil {
		r, err = router.New(stdlib.Name, stdlib.Options{})
		if err != nil {
			return nil, failure("router construction", err)
		}
	}
	if o.Output == nil {
		o.Output = os.Stdout
	}
	s := &Server{c: c, o: o, router: r, state: Created, gate: make(chan struct{}, 1), dbs: map[string]*sql.DB{}, caches: map[string]*cache.Manager{}, serveDone: make(chan struct{}), public: []byte(`{"format":"gomnium.public.v1","values":{}}`)}
	if o.Listener != nil {
		s.listener = o.Listener
		s.cleanup = append(s.cleanup, func(context.Context) error { return closeListener(o.Listener) })
	}
	// Ownership transfers only after all New validation has succeeded. Borrowed
	// resources are adopted into dependency maps later by Init.
	for _, name := range slices.Sorted(maps.Keys(o.Databases)) {
		d := o.Databases[name]
		if d.Owned {
			s.cleanup = append(s.cleanup, func(context.Context) error { return d.DB.Close() })
		}
	}
	for _, name := range slices.Sorted(maps.Keys(o.Caches)) {
		c := o.Caches[name]
		if c.Owned {
			s.cleanup = append(s.cleanup, func(context.Context) error { return c.Cache.Close() })
		}
	}
	if o.OwnScheduler {
		s.stops = append(s.stops, managedShutdown(o.Scheduler))
	}
	return s, nil
}
func cloneMap[K comparable, V any](m map[K]V) map[K]V {
	out := make(map[K]V, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
func nilValue(v any) bool {
	if v == nil {
		return true
	}
	r := reflect.ValueOf(v)
	switch r.Kind() {
	case reflect.Pointer, reflect.Func, reflect.Interface, reflect.Map, reflect.Slice, reflect.Chan:
		return r.IsNil()
	}
	return false
}
func (s *Server) State() State { s.mu.RLock(); defer s.mu.RUnlock(); return s.state }

func (s *Server) RegisterLocaleMetadata(items ...locale.Descriptor) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	known := map[string]locale.Descriptor{}
	for _, d := range s.localeMetadata.Descriptors() {
		known[d.Key] = d
	}
	additions := []locale.Descriptor{}
	for _, d := range items {
		if prev, ok := known[d.Key]; ok {
			if prev != d {
				return locale.ErrConflict
			}
			continue
		}
		known[d.Key] = d
		additions = append(additions, d)
	}
	return s.localeMetadata.Register(additions...)
}
func (s *Server) LocaleDescriptors() []locale.Descriptor { return s.localeMetadata.Descriptors() }

// SetApplications attaches the enabled catalog before route assembly.
func (s *Server) SetApplications(r *application.Registry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.applications = r
}
func (s *Server) ApplicationPermissionDefinitions() (map[string]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.applications == nil {
		return nil, nil
	}
	return s.applications.PermissionDefinitions()
}
func (s *Server) ApplicationModules() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.applications == nil {
		return nil
	}
	return s.applications.ApplicationModules()
}
func (s *Server) ApplicationPages() map[string][]application.Page {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.applications == nil {
		return nil
	}
	return s.applications.Pages()
}

// RegisterGrid records an installed grid during route assembly for administrative inspection.
func (s *Server) RegisterGrid(g *grid.Grid) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g.SetRequirementResolver(s.fieldRequirements)
	s.installedGrids = append(s.installedGrids, g)
}

// SetFieldRequirements installs the application resolver during route assembly.
func (s *Server) SetFieldRequirements(resolve grid.RequirementResolver) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fieldRequirements = resolve
	for _, g := range s.installedGrids {
		g.SetRequirementResolver(resolve)
	}
}
func (s *Server) GridPermissionMappings() []grid.PermissionMapping {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows := []grid.PermissionMapping{}
	for _, g := range s.installedGrids {
		rows = append(rows, g.PermissionMappings()...)
	}
	return rows
}
func (s *Server) Router() *router.Router { return s.router }

// Address reports the actual bound address, including an ephemeral port.
func (s *Server) Address() string      { s.mu.RLock(); defer s.mu.RUnlock(); return s.address }
func (s *Server) Logger() *slog.Logger { s.mu.RLock(); defer s.mu.RUnlock(); return s.log }
func (s *Server) Database(name string) (*sql.DB, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if name == "" {
		name = s.c.Database.Default
	}
	db := s.dbs[name]
	if db == nil {
		return nil, ErrDependency
	}
	return db, nil
}
func (s *Server) Cache(name string) (*cache.Manager, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if name == "" {
		name = s.c.Cache.Default
	}
	c := s.caches[name]
	if c == nil {
		return nil, ErrDependency
	}
	return c, nil
}
func (s *Server) Scheduler() (scheduler.Provider, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if nilValue(s.scheduler) {
		return nil, ErrDependency
	}
	return s.scheduler, nil
}
func (s *Server) Mailer() (*mailer.Mailer, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.mailer == nil {
		return nil, ErrDependency
	}
	return s.mailer, nil
}
func (s *Server) Locale() (*locale.Translator, error) {
	if s.o.Locale == nil {
		return nil, ErrDependency
	}
	return s.o.Locale, nil
}

// NewBindings creates the application's single Controller binding collection on
// this Server's Router. Register all executable descriptors here before Start.
// Returned bindings retain the native Controller Bind/Handle/Finalize APIs.
func (s *Server) NewBindings(descriptors ...*controller.Descriptor) (*controller.Bindings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state != Initialized || s.bindings != nil {
		return nil, ErrState
	}
	b, err := controller.NewBindings(s.router, descriptors...)
	if err != nil {
		return nil, err
	}
	s.bindings = b
	return b, nil
}

func (s *Server) acquire(ctx context.Context, wait bool) error {
	if ctx == nil {
		return invalid("nil context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if wait {
		select {
		case s.gate <- struct{}{}:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	select {
	case s.gate <- struct{}{}:
		return nil
	default:
		return ErrState
	}
}
func (s *Server) release()             { <-s.gate }
func (s *Server) setState(state State) { s.mu.Lock(); s.state = state; s.mu.Unlock() }
func (s *Server) operation(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	s.opCancel = cancel
	if s.shutdownRequested {
		cancel()
	}
	s.mu.Unlock()
	return ctx, func() { cancel(); s.mu.Lock(); s.opCancel = nil; s.mu.Unlock() }
}

// Init is idempotent after successful initialization, until startup begins.
// Failure is terminal and rolls back all attempted components and owned resources.
// Constructors may do local work without context; network checks and hooks are
// bounded by Server.InitTimeout and the caller context.
func (s *Server) Init(ctx context.Context) error {
	if err := s.acquire(ctx, false); err != nil {
		return err
	}
	defer s.release()
	if s.State() == Initialized {
		return nil
	}
	if s.State() != Created {
		return ErrState
	}
	ctx, finish := s.operation(ctx)
	defer finish()
	ctx, cancel := context.WithTimeout(ctx, s.c.Server.InitTimeout)
	defer cancel()
	if err := s.initialize(ctx); err != nil {
		return s.rollback(err)
	}
	if err := ctx.Err(); err != nil {
		return s.rollback(err)
	}
	s.mu.Lock()
	if s.shutdownRequested {
		s.mu.Unlock()
		return s.rollback(context.Canceled)
	}
	s.state = Initialized
	s.mu.Unlock()
	return nil
}

// Start finalizes routes, binds HTTP and starts managed services, then waits for
// the serving loop's accept handshake before publishing Running. A listener with
// SetDeadline is probed with an expired accept deadline, then reset; an opaque
// listener must accept its first real connection. ctx/InitTimeout bound this wait.
// Success confirms this handshake, never future network health. Runtime serving
// failure removes readiness and initiates cleanup; Run additionally waits/reports
// it. Applications using Start must arrange Shutdown for ordinary termination.
func (s *Server) Start(ctx context.Context) error {
	if err := s.acquire(ctx, false); err != nil {
		return err
	}
	defer s.release()
	if s.State() != Initialized {
		return ErrState
	}
	s.setState(Starting)
	ctx, finish := s.operation(ctx)
	defer finish()
	ctx, cancel := context.WithTimeout(ctx, s.c.Server.InitTimeout)
	defer cancel()
	if err := s.start(ctx); err != nil {
		return s.rollback(err)
	}
	return nil
}
func (s *Server) rollback(original error) error {
	s.mu.Lock()
	s.state = Failed
	s.shutdownRequested = true
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), s.c.Server.ShutdownTimeout)
	defer cancel()
	return errors.Join(original, s.drainHTTP(ctx), s.clean(ctx))
}
func (s *Server) clean(ctx context.Context) error {
	var result error
	for i := len(s.stops) - 1; i >= 0; i-- {
		result = errors.Join(result, failure("component shutdown", s.stops[i](ctx)))
	}
	s.stops = nil
	for i := len(s.cleanup) - 1; i >= 0; i-- {
		result = errors.Join(result, failure("resource cleanup", s.cleanup[i](ctx)))
	}
	s.cleanup = nil
	s.mu.Lock()
	s.shutdownRequested = true
	s.slowQueries = map[string]*postgres.SlowQueryLog{}
	s.dbs = map[string]*sql.DB{}
	s.caches = map[string]*cache.Manager{}
	s.mu.Unlock()
	return result
}

// Shutdown removes readiness immediately, drains HTTP using Shutdown, then stops
// components and closes owned resources in reverse order. On drain timeout it
// force-closes remaining HTTP connections before resource cleanup. Hijacked
// connections remain application-owned. Concurrent/repeated calls share one
// cleanup result; a waiting caller may stop waiting at its own deadline.
func (s *Server) Shutdown(ctx context.Context) error {
	if ctx == nil {
		return invalid("nil context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	s.shutdownRequested = true
	if s.opCancel != nil {
		s.opCancel()
	}
	if s.state != Stopped && s.state != Failed {
		s.state = Stopping
	}
	s.mu.Unlock()
	if err := s.acquire(ctx, true); err != nil {
		return err
	}
	defer s.release()
	s.mu.RLock()
	finished := s.state == Stopped
	previous := s.stopErr
	s.mu.RUnlock()
	if finished {
		return previous
	}
	s.setState(Stopping)
	ctx, cancel := context.WithTimeout(ctx, s.c.Server.ShutdownTimeout)
	defer cancel()
	err := s.drainHTTP(ctx)
	err = errors.Join(err, s.clean(ctx))
	s.mu.Lock()
	err = errors.Join(s.serveErr, err)
	s.stopErr = err
	s.state = Stopped
	s.mu.Unlock()
	return err
}

// Run initializes if necessary, starts once and waits for cancellation, SIGINT,
// SIGTERM or listener failure, then shuts down. Ordinary cancellation is success;
// serve and cleanup errors are retained. Run can follow explicit Init and setup.
func (s *Server) Run(ctx context.Context) error {
	if ctx == nil {
		return invalid("nil context")
	}
	ctx, cancel := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if s.State() == Created {
		if err := s.Init(ctx); err != nil {
			return err
		}
	}
	if err := s.Start(ctx); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
	case <-s.serveDone:
	}
	shutdownCtx, done := context.WithTimeout(context.Background(), s.c.Server.ShutdownTimeout)
	defer done()
	return s.Shutdown(shutdownCtx)
}
func closeListener(l net.Listener) error {
	err := l.Close()
	if errors.Is(err, net.ErrClosed) {
		return nil
	}
	return err
}

// GridReviewFields returns the registered schema independently of any user's grants.
func (s *Server) GridReviewFields() map[string][]grid.ReviewField {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := map[string][]grid.ReviewField{}
	for _, g := range s.installedGrids {
		id, fields := g.ReviewFields()
		result[id] = fields
	}
	return result
}

// SlowQueries returns a snapshot of an instrumented named pool, or nil.
// Callers must authorize access to statement templates before requesting details.
func (s *Server) SlowQueries(name string, details bool) *postgres.SlowQueryStats {
	s.mu.RLock()
	history := s.slowQueries[name]
	s.mu.RUnlock()
	return history.Snapshot(details)
}
