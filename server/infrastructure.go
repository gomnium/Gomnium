package server

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"github.com/go-viper/mapstructure/v2"
	"github.com/gomnium/gomnium/cache"
	_ "github.com/gomnium/gomnium/cache/memory"
	"github.com/gomnium/gomnium/config/koanf"
	"github.com/gomnium/gomnium/database"
	"github.com/gomnium/gomnium/database/postgres"
	"github.com/gomnium/gomnium/logger"
	logslog "github.com/gomnium/gomnium/logger/slog"
	"github.com/gomnium/gomnium/mailer"
	"github.com/gomnium/gomnium/mailer/smtp"
	"github.com/gomnium/gomnium/scheduler"
	_ "github.com/gomnium/gomnium/scheduler/gocron"
)

func snapshot(c Config) (Config, error) {
	c.Plugins = slices.Clone(c.Plugins)
	c.HTTP.Static = slices.Clone(c.HTTP.Static)
	c.HTTP.SPA.ExcludePrefixes = slices.Clone(c.HTTP.SPA.ExcludePrefixes)
	c.HTTP.CORS.Origins = slices.Clone(c.HTTP.CORS.Origins)
	c.HTTP.CORS.Methods = slices.Clone(c.HTTP.CORS.Methods)
	c.HTTP.CORS.Headers = slices.Clone(c.HTTP.CORS.Headers)
	c.HTTP.CORS.ExposedHeaders = slices.Clone(c.HTTP.CORS.ExposedHeaders)
	var err error
	copyProviders := func(m map[string]ProviderConfig) (map[string]ProviderConfig, error) {
		out := cloneMap(m)
		for k, p := range out {
			p.Options, err = copyOptions(p.Options)
			if err != nil {
				return nil, err
			}
			out[k] = p
		}
		return out, nil
	}
	c.Database.Connections, err = copyProviders(c.Database.Connections)
	if err != nil {
		return Config{}, err
	}
	c.Cache.Providers, err = copyProviders(c.Cache.Providers)
	if err != nil {
		return Config{}, err
	}
	c.Scheduler.Options, err = copyOptions(c.Scheduler.Options)
	return c, err
}
func copyOptions(m map[string]any) (map[string]any, error) {
	if m == nil {
		return nil, nil
	}
	// Koanf owns strict primitive-tree snapshots and decoding. This creates no
	// second configuration engine and rejects mutable arbitrary Go objects.
	p, err := koanfOptions(m)
	if err != nil {
		return nil, failure("provider options snapshot", err)
	}
	return p, nil
}

func validateOptions(c Config, o Options) error {
	if o.BannerFS != nil && (nilValue(o.BannerFS) || c.Server.Banner.Logo.File == "") {
		return invalid("banner filesystem requires logo.file and a nonnil FS")
	}
	if o.Scheduler != nil && nilValue(o.Scheduler) || o.SPAFS != nil && nilValue(o.SPAFS) {
		return invalid("typed-nil scheduler/filesystem")
	}
	if !nilValue(o.Scheduler) && !c.Scheduler.Enabled {
		return invalid("scheduler injection requires enabled")
	}
	if o.OwnScheduler && nilValue(o.Scheduler) {
		return invalid("own_scheduler without scheduler")
	}
	if o.Mailer != nil && !c.Mailer.Enabled {
		return invalid("mailer injection requires enabled")
	}
	if !nilValue(o.SPAFS) && (!c.HTTP.SPA.Enabled || c.HTTP.SPA.Directory != "") {
		return invalid("SPA source conflict")
	}
	if c.HTTP.SPA.Enabled && c.HTTP.SPA.Directory == "" && nilValue(o.SPAFS) {
		return invalid("SPA source missing")
	}
	if o.Output != nil && nilValue(o.Output) || o.LogOutput != nil && nilValue(o.LogOutput) || o.Listener != nil && nilValue(o.Listener) {
		return invalid("nil output/listener")
	}
	if o.Logger != nil && nilValue(o.Logger.Handler()) {
		return invalid("nil logger handler")
	}
	for _, m := range o.Middleware {
		if m == nil {
			return invalid("nil HTTP middleware")
		}
	}
	for _, check := range o.Checks {
		if check == nil {
			return invalid("nil readiness check")
		}
	}
	seen := map[string]bool{}
	for _, h := range o.Components {
		if !label(h.Name) || seen[h.Name] || h.Init == nil && h.Start == nil && h.Stop == nil {
			return invalid("components")
		}
		seen[h.Name] = true
	}
	checkProviders := func(configured map[string]ProviderConfig, available []string, injected map[string]bool, def string) error {
		for name, p := range configured {
			if !label(name) || injected[name] {
				return invalid("provider name or injection conflict")
			}
			if p.Disabled {
				continue
			}
			if !slices.Contains(available, strings.ToLower(p.Provider)) {
				return invalid("unknown provider; import its public package")
			}
			injected[name] = true
		}
		if def != "" && !injected[def] {
			return invalid("default dependency reference")
		}
		return nil
	}
	dbs := map[string]bool{}
	for n, d := range o.Databases {
		if !label(n) || d.DB == nil {
			return invalid("database injection")
		}
		dbs[n] = true
	}
	cs := map[string]bool{}
	for n, c := range o.Caches {
		if !label(n) || c.Cache == nil {
			return invalid("cache injection")
		}
		cs[n] = true
	}
	if err := checkProviders(c.Database.Connections, database.Providers(), dbs, c.Database.Default); err != nil {
		return err
	}
	if err := checkProviders(c.Cache.Providers, cache.Providers(), cs, c.Cache.Default); err != nil {
		return err
	}
	if c.Scheduler.Enabled && nilValue(o.Scheduler) && !slices.Contains(scheduler.Providers(), strings.ToLower(c.Scheduler.Provider)) {
		return invalid("scheduler provider")
	}
	var level slog.Level
	if err := level.UnmarshalText([]byte(c.Logging.Level)); err != nil {
		return invalid("logging.level")
	}
	if c.Logging.Format != "text" && c.Logging.Format != "json" {
		return invalid("logging.format")
	}
	return nil
}

func (s *Server) initialize(ctx context.Context) error {
	if err := s.initializeLogo(); err != nil {
		return err
	}
	log := s.o.Logger
	if log == nil {
		var level slog.Level
		_ = level.UnmarshalText([]byte(s.c.Logging.Level))
		var err error
		log, err = logger.New(logslog.Name, logslog.Options{Level: level, Format: logslog.Format(s.c.Logging.Format), Output: s.o.LogOutput})
		if err != nil {
			return failure("logging initialization", err)
		}
	}
	s.mu.Lock()
	s.log = log
	s.checks = append([]Check(nil), s.o.Checks...)
	s.mu.Unlock()
	// Own injected resources before any fallible work, so rollback cleans every
	// explicit ownership transfer, even those not yet health-checked.
	for _, name := range slices.Sorted(maps.Keys(s.o.Databases)) {
		d := s.o.Databases[name]
		s.mu.Lock()
		s.dbs[name] = d.DB
		s.mu.Unlock()
	}
	for _, name := range slices.Sorted(maps.Keys(s.o.Caches)) {
		c := s.o.Caches[name]
		s.mu.Lock()
		s.caches[name] = c.Cache
		s.mu.Unlock()
	}
	for _, name := range slices.Sorted(maps.Keys(s.c.Database.Connections)) {
		p := s.c.Database.Connections[name]
		if p.Disabled {
			continue
		}
		var options any = p.Options
		if strings.EqualFold(p.Provider, postgres.Name) {
			var typed postgres.Options
			if err := decodeBuiltin(p.Options, &typed); err != nil {
				return failure("database options", err)
			}
			if typed.SlowQueryThreshold > 0 {
				history := typed.MonitorSlowQueries(log.With("database", name))
				s.mu.Lock()
				if s.slowQueries == nil {
					s.slowQueries = make(map[string]*postgres.SlowQueryLog)
				}
				s.slowQueries[name] = history
				s.mu.Unlock()
			}
			options = typed
		}
		db, err := database.New(p.Provider, options)
		if err != nil {
			return failure("database construction", err)
		}
		s.cleanup = append(s.cleanup, func(context.Context) error { return db.Close() })
		s.mu.Lock()
		s.dbs[name] = db
		s.mu.Unlock()
	}
	for _, name := range slices.Sorted(maps.Keys(s.dbs)) {
		db := s.dbs[name]
		if err := db.PingContext(ctx); err != nil {
			return failure("database readiness", err)
		}
		s.checks = append(s.checks, db.PingContext)
	}
	for _, name := range slices.Sorted(maps.Keys(s.c.Cache.Providers)) {
		p := s.c.Cache.Providers[name]
		if p.Disabled {
			continue
		}
		options := p.Options
		if options == nil {
			options = map[string]any{}
		}
		c, err := cache.New(p.Provider, options)
		if err != nil {
			return failure("cache construction", err)
		}
		s.cleanup = append(s.cleanup, func(context.Context) error { return c.Close() })
		s.mu.Lock()
		s.caches[name] = c
		s.mu.Unlock()
	}
	if err := s.configureHTTP(); err != nil {
		return err
	}
	if s.o.Auth != nil {
		if err := s.router.SetGuard(s.o.Auth); err != nil {
			return failure("authentication guard", err)
		}
		if err := s.router.Use(s.o.Auth.Middleware); err != nil {
			return failure("authentication middleware", err)
		}
	}
	if s.c.Mailer.Enabled {
		m := s.o.Mailer
		if m == nil {
			c := s.c.Mailer.SMTP
			t, err := smtp.New(smtp.Options{Host: c.Host, Port: c.Port, Username: c.Username, Password: c.Password, TLSMode: smtp.TLSMode(c.TLSMode), AuthMechanism: smtp.AuthMechanism(c.AuthMechanism), ConnectTimeout: c.ConnectTimeout, SendTimeout: c.SendTimeout})
			if err != nil {
				return failure("SMTP configuration", err)
			}
			m, err = mailer.New(mailer.Options{From: s.c.Mailer.From, Timeout: s.c.Mailer.Timeout, MessageIDDomain: s.c.Mailer.MessageIDDomain, Transport: t})
			if err != nil {
				return failure("mailer configuration", err)
			}
		}
		s.mu.Lock()
		s.mailer = m
		s.mu.Unlock()
	}
	if s.c.Scheduler.Enabled {
		p := s.o.Scheduler
		owned := s.o.OwnScheduler
		if nilValue(p) {
			options := s.c.Scheduler.Options
			if options == nil {
				options = map[string]any{}
			}
			var err error
			p, err = scheduler.New(s.c.Scheduler.Provider, options)
			if err != nil {
				return failure("scheduler construction", err)
			}
			owned = true
		}
		if owned && !s.o.OwnScheduler {
			s.stops = append(s.stops, managedShutdown(p))
		}
		s.mu.Lock()
		s.scheduler = p
		s.mu.Unlock()
		if interval := s.c.Scheduler.DatabaseCheckInterval; interval > 0 {
			for _, name := range slices.Sorted(maps.Keys(s.dbs)) {
				db := s.dbs[name]
				id, err := p.Add(scheduler.JobSpec{Name: "database.ping." + name, Schedule: scheduler.Interval(interval), Singleton: true}, func(ctx context.Context) error {
					check, cancel := context.WithTimeout(ctx, s.c.Server.InitTimeout)
					defer cancel()
					if err := db.PingContext(check); err != nil {
						if ctx.Err() != nil {
							return ctx.Err()
						}
						return errors.New("database connection check failed")
					}
					return nil
				})
				if err != nil {
					return failure("schedule database check", err)
				}
				if !owned {
					s.cleanup = append(s.cleanup, func(context.Context) error { return p.Remove(id) })
				}
			}
		}
	}
	for _, h := range s.o.Components {
		if h.Stop != nil {
			s.stops = append(s.stops, h.Stop)
		}
		if h.Init != nil {
			if err := h.Init(ctx, s); err != nil {
				return failure("component initialization", err)
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	return nil
}

// Scheduler rejects already-cancelled contexts without initiating shutdown. HTTP
// draining or an earlier component may have exhausted our shared budget. Always
// initiate its permanent cancellation/drain, bounding only this caller's wait.
// The one waiter lasts until native shutdown completes, just like the provider's
// own documented asynchronous drain; tasks must cooperate with cancellation.
func managedShutdown(p scheduler.Provider) func(context.Context) error {
	return func(ctx context.Context) error {
		done := make(chan struct{})
		var err error
		go func() { defer close(done); err = p.Shutdown(context.Background()) }()
		select {
		case <-done:
			return err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// Built-in postgres deliberately has no Registry decoder. Convert here without
// changing its API; TLS customization remains typed/application-injected.
func decodeBuiltin(m map[string]any, out any) error {
	if _, ok := m["tls"]; ok {
		return invalid("TLS options require typed injection")
	}
	d, err := mapstructure.NewDecoder(&mapstructure.DecoderConfig{Result: out, ErrorUnused: true, DisableUnmarshaler: true, DecodeHook: mapstructure.StringToTimeDurationHookFunc(), MatchName: func(a, b string) bool { return strings.EqualFold(strings.ReplaceAll(a, "_", ""), b) }})
	if err != nil {
		return err
	}
	return d.Decode(m)
}

// Reject arbitrary object trees and retain integer/duration values. Config's
// existing immutable source snapshot is reused for provider options.
func koanfOptions(m map[string]any) (map[string]any, error) {
	p, err := koanf.New(koanf.Options{Defaults: map[string]any{"options": m}})
	if err != nil {
		return nil, err
	}
	var out struct {
		Options map[string]any `koanf:"options"`
	}
	err = p.Load(&out)
	return out.Options, err
}
