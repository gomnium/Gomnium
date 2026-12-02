package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gomnium/gomnium/cache"
	"github.com/gomnium/gomnium/cache/memory"
	"github.com/gomnium/gomnium/database"
	"github.com/gomnium/gomnium/locale"
	"github.com/gomnium/gomnium/mailer"
	"github.com/gomnium/gomnium/scheduler"
)

var providerID atomic.Int64

func providerName() string { return fmt.Sprintf("server-test-%d", providerID.Add(1)) }
func TestDatabaseCacheOwnershipAndReadiness(t *testing.T) {
	for _, owned := range []bool{false, true} {
		t.Run(fmt.Sprint(owned), func(t *testing.T) {
			db, mock, err := sqlmock.New(sqlmock.MonitorPingsOption(true))
			must(t, err)
			defer db.Close()
			mock.ExpectPing()
			mock.ExpectPing()
			cache, err := cache.New("memory", memory.Options{GCInterval: -1})
			must(t, err)
			defer cache.Close()
			c := testConfig()
			c.Database.Default = "main"
			c.Cache.Default = "shared"
			s := newApp(t, Options{Config: c, Databases: map[string]DatabaseResource{"main": {DB: db, Owned: owned}}, Caches: map[string]CacheResource{"shared": {Cache: cache, Owned: owned}}})
			must(t, s.Init(t.Context()))
			got, err := s.Database("")
			must(t, err)
			if got != db {
				t.Fatal("pool recreated")
			}
			cached, err := s.Cache("")
			must(t, err)
			if cached != cache {
				t.Fatal("cache recreated")
			}
			must(t, s.Start(t.Context()))
			mock.ExpectPing().WillReturnError(errors.New("private network"))
			if s.Ready(t.Context()) {
				t.Fatal("failed database marked ready")
			}
			if owned {
				mock.ExpectClose()
			}
			must(t, s.Shutdown(t.Context()))
			if owned {
				if _, err = cache.Stats(); !errors.Is(err, cachepkgErrClosed()) {
					t.Fatal(err)
				}
			} else {
				must(t, cache.Set("still-open", true, time.Minute))
				mock.ExpectPing()
				must(t, db.PingContext(t.Context()))
			}
			must(t, mock.ExpectationsWereMet())
		})
	}
}
func cachepkgErrClosed() error { return cache.ErrClosed }

func TestConfiguredProvidersAndCleanup(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.MonitorPingsOption(true))
	must(t, err)
	name := providerName()
	must(t, database.Register(name, func(map[string]any) (*sql.DB, error) { return db, nil }, func(m map[string]any) (map[string]any, error) { return m, nil }))
	mock.ExpectPing()
	mock.ExpectPing()
	mock.ExpectClose()
	c := testConfig()
	c.Database = DatabaseConfig{Default: "main", Connections: map[string]ProviderConfig{"main": {Provider: name, Options: map[string]any{}}}}
	c.Cache = CacheConfig{Default: "memory", Providers: map[string]ProviderConfig{"memory": {Provider: "memory", Options: map[string]any{"gc_interval": "-1s"}}, "unused": {Disabled: true}}}
	c.Scheduler.Enabled = true
	c.Scheduler.Options = map[string]any{"max_concurrent": 1}
	c.Mailer = MailerConfig{Enabled: true, From: "Example <app@example.test>", MessageIDDomain: "example.test", SMTP: SMTPConfig{Host: "smtp.example.test", TLSMode: "starttls"}}
	s := newApp(t, Options{Config: c, Components: []Component{{Name: "dependent", Init: func(ctx context.Context, s *Server) error { _, err := s.Database(""); return err }}}})
	must(t, s.Init(t.Context()))
	sched, err := s.Scheduler()
	must(t, err)
	if sched.Status() != scheduler.Created {
		t.Fatal(sched.Status())
	}
	_, err = sched.Add(scheduler.JobSpec{Schedule: scheduler.IntervalSchedule{Every: time.Hour}}, func(context.Context) error { return nil })
	must(t, err)
	_, err = s.Mailer()
	must(t, err)
	must(t, s.Start(t.Context()))
	if sched.Status() != scheduler.Running {
		t.Fatal(sched.Status())
	}
	must(t, s.Shutdown(t.Context()))
	if sched.Status() != scheduler.Closed {
		t.Fatal(sched.Status())
	}
	must(t, mock.ExpectationsWereMet())
	if _, err = database.Default(); err == nil {
		t.Fatal("published a global database")
	}
}

func TestInitializationFailuresAreSafe(t *testing.T) {
	private := errors.New("DO_NOT_LEAK")
	dbName := providerName()
	must(t, database.Register(dbName, func(map[string]any) (*sql.DB, error) { return nil, private }, func(m map[string]any) (map[string]any, error) { return m, nil }))
	cacheName := providerName()
	must(t, cache.Register(cacheName, func(map[string]any) (cache.Provider, error) { return nil, private }, func(m map[string]any) (map[string]any, error) { return m, nil }))
	schedulerName := providerName()
	must(t, scheduler.Register(schedulerName, func(map[string]any) (scheduler.Provider, error) { return nil, private }, func(m map[string]any) (map[string]any, error) { return m, nil }))
	for _, mutate := range []func(*Config){
		func(c *Config) {
			c.Database.Connections = map[string]ProviderConfig{"main": {Provider: dbName, Options: map[string]any{}}}
		},
		func(c *Config) {
			c.Database.Connections = map[string]ProviderConfig{"main": {Provider: "postgres", Options: map[string]any{"url": "DO_NOT_LEAK malformed"}}}
		},
		func(c *Config) {
			c.Database.Connections = map[string]ProviderConfig{"main": {Provider: "postgres", Options: map[string]any{"url": "x", "unknown": "DO_NOT_LEAK"}}}
		},
		func(c *Config) {
			c.Cache.Providers = map[string]ProviderConfig{"main": {Provider: cacheName, Options: map[string]any{}}}
		},
		func(c *Config) {
			c.Cache.Providers = map[string]ProviderConfig{"main": {Provider: "memory", Options: map[string]any{"bad": "DO_NOT_LEAK"}}}
		},
		func(c *Config) { c.Scheduler.Enabled = true; c.Scheduler.Provider = schedulerName },
		func(c *Config) { c.Mailer.Enabled = true },
		func(c *Config) {
			c.Mailer.Enabled = true
			c.Mailer.From = "bad"
			c.Mailer.SMTP.Host = "smtp.example.test"
		},
	} {
		c := testConfig()
		mutate(&c)
		s := newApp(t, Options{Config: c})
		err := s.Init(t.Context())
		if err == nil || strings.Contains(err.Error(), "DO_NOT_LEAK") || s.State() != Failed {
			t.Fatal(err)
		}
	}
	if err := decodeBuiltin(map[string]any{"tls": "unsafe"}, &struct{}{}); err == nil {
		t.Fatal("dynamic TLS accepted")
	}
	var o struct {
		ConnectTimeout time.Duration
		MaxOpenConns   int
	}
	must(t, decodeBuiltin(map[string]any{"connect_timeout": "5s", "max_open_conns": 3}, &o))
	if o.ConnectTimeout != 5*time.Second || o.MaxOpenConns != 3 {
		t.Fatal(o)
	}
	db, mock, err := sqlmock.New(sqlmock.MonitorPingsOption(true))
	must(t, err)
	mock.ExpectPing().WillReturnError(private)
	mock.ExpectClose()
	s := newApp(t, Options{Databases: map[string]DatabaseResource{"main": {DB: db, Owned: true}}})
	err = s.Init(t.Context())
	if !errors.Is(err, private) || strings.Contains(err.Error(), "DO_NOT_LEAK") {
		t.Fatal(err)
	}
	must(t, mock.ExpectationsWereMet())
}

type testScheduler struct {
	scheduler.Provider
	startErr      error
	starts, stops atomic.Int32
}

func (s *testScheduler) Start() error                   { s.starts.Add(1); return s.startErr }
func (s *testScheduler) Shutdown(context.Context) error { s.stops.Add(1); return nil }
func (s *testScheduler) Status() scheduler.Status       { return scheduler.Created }

func TestInjectedOptionalServices(t *testing.T) {
	mail, err := mailer.New(mailer.Options{Transport: mailer.TransportFunc(func(context.Context, mailer.Delivery) error { return nil })})
	must(t, err)
	state := locale.EmptyState()
	state.Languages["en"] = locale.Language{Tag: "en", Name: "English", Default: true, Enabled: true}
	snap, err := locale.NewSnapshot(state)
	must(t, err)
	translator, err := locale.New(snap)
	must(t, err)
	for _, owned := range []bool{false, true} {
		p := &testScheduler{}
		c := testConfig()
		c.Scheduler.Enabled = true
		c.Mailer.Enabled = true
		s := newApp(t, Options{Config: c, Scheduler: p, OwnScheduler: owned, Mailer: mail, Locale: translator})
		must(t, s.Init(t.Context()))
		got, err := s.Locale()
		must(t, err)
		if got != translator {
			t.Fatal("translator replaced")
		}
		m, err := s.Mailer()
		must(t, err)
		if m != mail {
			t.Fatal("mailer replaced")
		}
		must(t, s.Start(t.Context()))
		must(t, s.Shutdown(t.Context()))
		if p.starts.Load() != int32(boolInt(owned)) || p.stops.Load() != int32(boolInt(owned)) {
			t.Fatal(p.starts.Load(), p.stops.Load())
		}
	}
	p := &testScheduler{startErr: errors.New("private")}
	c := testConfig()
	c.Scheduler.Enabled = true
	s := newApp(t, Options{Config: c, Scheduler: p, OwnScheduler: true})
	must(t, s.Init(t.Context()))
	if err = s.Start(t.Context()); !errors.Is(err, p.startErr) {
		t.Fatal(err)
	}
	if p.stops.Load() != 1 {
		t.Fatal(p.stops.Load())
	}
	for _, o := range []Options{{Config: testConfig(), Scheduler: p}, {Config: testConfig(), Mailer: mail}, {Config: testConfig(), Output: (*os.File)(nil)}} {
		if _, err = New(o); err == nil {
			t.Fatal("invalid injection accepted")
		}
	}
}
