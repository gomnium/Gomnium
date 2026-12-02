package server

import (
	"context"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gomnium/gomnium/router"
	"github.com/gomnium/gomnium/router/middleware/cors"
)

func safeName(s string) bool {
	if !fs.ValidPath(s) || s == "." || strings.ContainsAny(s, "\\\x00") {
		return false
	}
	for _, p := range strings.Split(s, "/") {
		if strings.HasPrefix(p, ".") {
			return false
		}
	}
	return true
}

// openRoot deliberately rejects working/repository/filesystem roots and common
// private files at the root. This is a configuration mistake guard, not a secret
// classifier: operators must supply a dedicated trusted public asset tree.
func (s *Server) openRoot(directory string) (*os.Root, error) {
	abs, err := filepath.Abs(directory)
	if err != nil {
		return nil, failure("static directory", err)
	}
	abs, err = filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, failure("static directory", err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, failure("working directory", err)
	}
	cwd, err = filepath.EvalSymlinks(cwd)
	if err != nil {
		return nil, failure("working directory", err)
	}
	if abs == cwd || filepath.Dir(abs) == abs {
		return nil, invalid("dedicated public directory required")
	}
	r, err := os.OpenRoot(abs)
	if err != nil {
		return nil, failure("static directory", err)
	}
	s.cleanup = append(s.cleanup, func(context.Context) error { return r.Close() })
	for _, name := range []string{"go.mod", ".git", ".env", "config.yaml", "config.toml", "config.json", "id_rsa", "id_ed25519"} {
		if _, err := r.Lstat(name); err == nil {
			return nil, invalid("private files in public directory")
		}
	}
	return r, nil
}

func (s *Server) configureHTTP() error {
	if s.c.HTTP.CORS.Enabled {
		m, err := cors.New(s.c.HTTP.CORS.options())
		if err != nil {
			return failure("CORS configuration", err)
		}
		if err = s.router.Use(m); err != nil {
			return failure("CORS installation", err)
		}
	}
	mounts := append([]StaticConfig(nil), s.c.HTTP.Static...)
	if s.c.Locale.PublicDirectory != "" {
		mounts = append(mounts, StaticConfig{Path: s.c.Locale.Path, Directory: s.c.Locale.PublicDirectory})
	}
	for _, m := range mounts {
		directory := m.Directory
		name := ""
		if m.File != "" {
			directory = filepath.Dir(m.File)
			name = filepath.Base(m.File)
		}
		r, err := s.openRoot(directory)
		if err != nil {
			return err
		}
		g, err := s.router.Group("")
		if err != nil {
			return failure("static group", err)
		}
		policy := m.CacheControl
		if policy == "" {
			policy = "no-cache"
		}
		if err = g.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Cache-Control", policy)
				next.ServeHTTP(w, r)
			})
		}); err != nil {
			return failure("static cache policy", err)
		}
		if m.Directory != "" {
			err = g.AddPublicDir(strings.TrimSuffix(m.Path, "/"), r)
		} else {
			err = g.AddPublicFile(m.Path, r, name)
		}
		if err != nil {
			return failure("static registration", err)
		}
	}
	if s.c.HTTP.SPA.Enabled {
		files := s.o.SPAFS
		if nilValue(files) {
			r, err := s.openRoot(s.c.HTTP.SPA.Directory)
			if err != nil {
				return err
			}
			files = r.FS()
		}
		excluded := append([]string(nil), s.c.HTTP.SPA.ExcludePrefixes...)
		for _, m := range mounts {
			// Exact-root files reserve only "/", not every SPA navigation.
			if m.Path != "/" {
				excluded = append(excluded, strings.TrimSuffix(m.Path, "/"))
			}
		}
		if s.c.HTTP.Health.Enabled {
			excluded = append(excluded, s.c.HTTP.Health.LivePath, s.c.HTTP.Health.ReadyPath)
		}
		if s.c.HTTP.PublicConfigPath != "" {
			excluded = append(excluded, s.c.HTTP.PublicConfigPath)
		}
		if err := s.router.SetSPAFallback(router.SPAOptions{FS: files, Index: s.c.HTTP.SPA.Index, Prefix: s.c.HTTP.SPA.Prefix, ExcludePrefixes: excluded}); err != nil {
			return failure("SPA configuration", err)
		}
	}
	if s.c.HTTP.Health.Enabled {
		if err := s.router.GET(s.c.HTTP.Health.LivePath, http.HandlerFunc(s.live)); err != nil {
			return failure("liveness registration", err)
		}
		if err := s.router.GET(s.c.HTTP.Health.ReadyPath, http.HandlerFunc(s.ready)); err != nil {
			return failure("readiness registration", err)
		}
	}
	if s.c.HTTP.PublicConfigPath != "" {
		if err := s.router.GET(s.c.HTTP.PublicConfigPath, http.HandlerFunc(s.publicConfig)); err != nil {
			return failure("public configuration registration", err)
		}
	}
	return nil
}

func (s *Server) start(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.bindings != nil {
		if _, err := s.bindings.Finalize(); err != nil {
			return failure("Controller binding finalization", err)
		}
	}
	h, err := s.router.Finalize()
	if err != nil {
		return failure("Router finalization", err)
	}
	for i := len(s.o.Middleware) - 1; i >= 0; i-- {
		h = s.o.Middleware[i](h)
		if nilValue(h) {
			return invalid("nil outer middleware handler")
		}
	}
	listener := s.listener
	if listener == nil {
		listener, err = (&net.ListenConfig{}).Listen(ctx, "tcp", net.JoinHostPort(s.c.Server.Host, strconv.Itoa(s.c.Server.Port)))
		if err != nil {
			return failure("HTTP listen", err)
		}
		s.cleanup = append(s.cleanup, func(context.Context) error { return closeListener(listener) })
	}
	if !nilValue(s.scheduler) && (s.o.OwnScheduler || nilValue(s.o.Scheduler)) {
		if err := s.scheduler.Start(); err != nil {
			return failure("scheduler startup", err)
		}
	}
	for _, h := range s.o.Components {
		if h.Start != nil {
			if err := h.Start(ctx); err != nil {
				return failure("component startup", err)
			}
		}
	}
	for _, check := range s.checks {
		if err := check(ctx); err != nil {
			return failure("startup readiness", err)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	c := s.c.HTTP
	s.http = &http.Server{Handler: h, ReadHeaderTimeout: c.ReadHeaderTimeout, ReadTimeout: c.ReadTimeout, WriteTimeout: c.WriteTimeout, IdleTimeout: c.IdleTimeout, MaxHeaderBytes: c.MaxHeaderBytes, ErrorLog: log.New(safeHTTPLog{s.log}, "", 0)}
	s.mu.Lock()
	if s.shutdownRequested {
		s.mu.Unlock()
		return context.Canceled
	}
	s.mu.Unlock()
	if err := s.startServing(ctx, listener); err != nil {
		return err
	}
	if s.c.Server.Banner.Enabled {
		if err := s.WriteBanner(s.o.Output); err != nil {
			s.log.Warn("startup banner output failed")
		}
	}
	s.mu.RLock()
	err = s.serveErr
	s.mu.RUnlock()
	if err != nil {
		return err
	}
	return nil
}

// Ready does not run checks until Running. Each call has a shared bounded budget;
// checks run serially, without goroutine abandonment. No dependency names/errors
// are exposed. Cooperative checks must honor the deadline.
func (s *Server) Ready(ctx context.Context) bool {
	if ctx == nil || !s.runningHTTP() {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, s.c.HTTP.Health.Timeout)
	defer cancel()
	for _, check := range s.checks {
		if ctx.Err() != nil || check(ctx) != nil {
			return false
		}
	}
	return ctx.Err() == nil && s.runningHTTP()
}

func (s *Server) runningHTTP() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state == Running && s.serveAlive
}
func healthResponse(w http.ResponseWriter, r *http.Request, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	if r.Method != "HEAD" {
		_, _ = w.Write([]byte(body))
	}
}
func (s *Server) live(w http.ResponseWriter, r *http.Request) {
	state := s.State()
	if state == Stopped || state == Failed {
		healthResponse(w, r, 503, `{"status":"unavailable"}`)
		return
	}
	healthResponse(w, r, 200, `{"status":"alive"}`)
}
func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	if !s.Ready(r.Context()) {
		healthResponse(w, r, 503, `{"status":"not_ready"}`)
		return
	}
	healthResponse(w, r, 200, `{"status":"ready"}`)
}
