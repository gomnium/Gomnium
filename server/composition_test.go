package server

import (
	"context"
	"net/http"
	"net/http/cookiejar"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/alexedwards/scs/v2"
	"github.com/alexedwards/scs/v2/memstore"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/middleware/authentication"
	authorization "github.com/gomnium/gomnium/auth/middleware/rbac"
	"github.com/gomnium/gomnium/auth/rbac"
	"github.com/gomnium/gomnium/auth/session"
	"github.com/gomnium/gomnium/controller"
	"github.com/gomnium/gomnium/mailer"
	"github.com/gomnium/gomnium/mailer/queue"
	"github.com/gomnium/gomnium/router"
	"github.com/gomnium/gomnium/scheduler"
)

type accounts struct {
	auth.UserStore
	disabled atomic.Bool
}

type emptyQueue struct {
	queue.Store
	called chan struct{}
	once   sync.Once
}

func (q *emptyQueue) Claim(ctx context.Context, _ time.Duration, _ int) (*queue.Claim, error) {
	q.once.Do(func() { close(q.called) })
	return nil, ctx.Err()
}

func TestExplicitMailerQueueWorkerJob(t *testing.T) {
	q := &emptyQueue{called: make(chan struct{})}
	worker, err := queue.NewWorker(queue.WorkerOptions{Store: q, Transport: mailer.TransportFunc(func(context.Context, mailer.Delivery) error { t.Error("empty queue sent email"); return nil })})
	must(t, err)
	c := testConfig()
	c.Scheduler.Enabled = true
	s := newApp(t, Options{Config: c})
	must(t, s.Init(t.Context()))
	p, err := s.Scheduler()
	must(t, err)
	_, err = p.Add(scheduler.JobSpec{Name: "outgoing-mail", Singleton: true, Schedule: scheduler.IntervalSchedule{Every: 10 * time.Millisecond}}, func(ctx context.Context) error { _, err := worker.ProcessOnce(ctx); return err })
	must(t, err)
	select {
	case <-q.called:
		t.Fatal("worker ran before Start")
	default:
	}
	must(t, s.Start(t.Context()))
	select {
	case <-q.called:
	case <-time.After(time.Second):
		t.Fatal("explicit worker job did not run")
	}
	must(t, s.Shutdown(t.Context()))
	if p.Status() != scheduler.Closed {
		t.Fatal(p.Status())
	}
}

func (a *accounts) Find(_ context.Context, k auth.Key) (auth.User, error) {
	return auth.User{ID: k.Subject, Disabled: a.disabled.Load()}, nil
}

type permissions struct{ deny atomic.Bool }

func (p *permissions) Check(_ context.Context, actor auth.Principal, _ rbac.Match, _ []string) (bool, error) {
	return actor.Valid() && !p.deny.Load(), nil
}

func TestAuthSessionsRBACControllerComposition(t *testing.T) {
	store := &accounts{}
	service, err := auth.NewService(auth.Options{Store: store})
	must(t, err)
	principal, err := service.Resume(t.Context(), auth.SessionRecord{UserID: "operator", Key: auth.Key{Provider: "local", Issuer: "local", Subject: "operator"}, AuthenticatedAt: time.Now()})
	must(t, err)
	// This isolated manager needs no cleanup worker; all requests share this
	// single manager, so its zero private context key cannot collide with another.
	scsManager := &scs.SessionManager{Store: memstore.NewWithCleanupInterval(0), Codec: scs.GobCodec{}, Cookie: scs.SessionCookie{Persist: true}}
	sessions, err := session.New(session.Options{Manager: scsManager, Origin: "http://localhost", AllowLocalhost: true})
	must(t, err)
	adapter, err := authentication.New(service, sessions)
	must(t, err)
	policy := &permissions{}
	authorizer, err := rbac.New(policy)
	must(t, err)
	az, err := authorization.New(authorizer)
	must(t, err)
	db, mock, err := sqlmock.New(sqlmock.MonitorPingsOption(true))
	must(t, err)
	mock.ExpectPing()
	mock.ExpectPing()
	mock.ExpectClose()
	t.Cleanup(func() { must(t, mock.ExpectationsWereMet()) })
	cfg := testConfig()
	cfg.Database.Default = "main"
	cfg.Cache = CacheConfig{Default: "main", Providers: map[string]ProviderConfig{"main": {Provider: "memory", Options: map[string]any{"gc_interval": "-1s"}}}}
	cfg.HTTP.SPA.Enabled = true
	cfg.HTTP.SPA.Index = "testdata/public/index.html"
	dir := t.TempDir()
	writeFile(t, dir, "hello.txt", "public asset")
	cfg.HTTP.Static = []StaticConfig{{Path: "/assets", Directory: dir}}
	s := newApp(t, Options{Config: cfg, Auth: adapter, SPAFS: assets, Databases: map[string]DatabaseResource{"main": {DB: db, Owned: true}}, Middleware: []router.Middleware{sessions.Middleware}})
	must(t, s.Init(t.Context()))
	must(t, s.Router().GET("/test-login", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		must(t, sessions.Establish(r.Context(), principal))
		w.WriteHeader(204)
	})))
	must(t, s.Router().AddSecureRoute("GET", "/secure", controller.Action(func(c *controller.Context) error { return c.Text(200, "allowed") }), router.RouteOptions{Middleware: []router.Middleware{az.Require("employees:read")}}))
	must(t, s.Start(t.Context()))
	for _, path := range []string{"/assets/hello.txt", "/employees/42"} {
		if code, _, _ := request(t, s, "GET", path); code != 200 {
			t.Fatal(path, code)
		}
	}
	if code, _, _ := request(t, s, "GET", "/secure"); code != 401 {
		t.Fatal(code)
	}
	jar, err := cookiejar.New(nil)
	must(t, err)
	client := &http.Client{Jar: jar, Timeout: time.Second}
	for _, tc := range []struct {
		path   string
		status int
	}{{"/test-login", 204}, {"/secure", 200}, {"/secure", 403}, {"/secure", 401}} {
		if tc.status == 403 {
			policy.deny.Store(true)
		}
		if tc.status == 401 {
			store.disabled.Store(true)
		}
		resp, err := client.Get("http://" + s.Address() + tc.path)
		must(t, err)
		resp.Body.Close()
		if resp.StatusCode != tc.status {
			t.Fatal(tc, resp.StatusCode)
		}
	}
}
