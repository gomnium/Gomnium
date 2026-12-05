// Package postgres composes optional PostgreSQL-backed account, RBAC,
// session and API key services. The caller owns the database and scheduler.
package postgres

import (
	"context"
	"database/sql"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/admin"
	admindb "github.com/gomnium/gomnium/auth/admin/postgres"
	keys "github.com/gomnium/gomnium/auth/apikey/postgres"
	"github.com/gomnium/gomnium/auth/local"
	"github.com/gomnium/gomnium/auth/middleware/authentication"
	authorization "github.com/gomnium/gomnium/auth/middleware/rbac"
	"github.com/gomnium/gomnium/auth/rbac"
	policy "github.com/gomnium/gomnium/auth/rbac/store/orm"
	"github.com/gomnium/gomnium/auth/session"
	sessions "github.com/gomnium/gomnium/auth/session/postgres"
	accounts "github.com/gomnium/gomnium/auth/store/orm"
	"github.com/gomnium/gomnium/controller"
	"github.com/gomnium/gomnium/grid"
	"github.com/gomnium/gomnium/router"
	"github.com/gomnium/gomnium/scheduler"
)

type Options struct {
	Origin, ManagementPermission string
	AllowLocalhost               bool
	InactivityDays               int
}

type Runtime struct {
	management       string
	Sessions         *sessions.Store
	APIKeys          *keys.Store
	Accounts         *accounts.Store
	AccountAdmin     *admin.Service
	AccountDirectory *admindb.Directory
	PolicyStore      *policy.Store
	Service          *auth.Service
	Local            *local.Provider
	Browser          *session.Manager
	Authentication   *authentication.Adapter
	Authorization    *authorization.Adapter
	Authorizer       *rbac.Authorizer
}

// New performs no migrations, grants, scheduling or router changes.
func New(db *sql.DB, o Options) (*Runtime, error) {
	r := &Runtime{management: o.ManagementPermission}
	var err error
	if r.Accounts, err = accounts.New(accounts.Options{DB: db, Dialect: "postgres"}); err != nil {
		return nil, err
	}
	if r.PolicyStore, err = policy.New(policy.Options{DB: db, Dialect: "postgres", ManagementPermission: o.ManagementPermission}); err != nil {
		return nil, err
	}
	if r.Local, err = local.New(local.Options{Store: r.Accounts}); err != nil {
		return nil, err
	}
	if r.Service, err = auth.NewService(auth.Options{Store: r.Accounts}); err != nil {
		return nil, err
	}
	if r.Authorizer, err = rbac.New(r.PolicyStore); err != nil {
		return nil, err
	}
	if r.APIKeys, err = keys.New(db, r.PolicyStore, r.Authorizer, o.ManagementPermission); err != nil {
		return nil, err
	}
	if r.Authorization, err = authorization.New(r.Authorizer); err != nil {
		return nil, err
	}
	directory, err := admindb.NewWithInactivityDefault(db, o.InactivityDays)
	if err != nil {
		return nil, err
	}
	r.AccountDirectory = directory
	r.AccountAdmin, err = admin.New(directory, r.Accounts, r.Authorizer, r.Local, nil)
	if err != nil {
		return nil, err
	}
	// Construct only the manager needed by this router. scs.New also starts
	// a temporary in-memory store's cleanup worker.
	raw := &scs.SessionManager{Codec: scs.GobCodec{}, Cookie: scs.SessionCookie{Persist: true}}
	persistent, err := sessions.New(sessions.Options{DB: db, ActivityCodec: raw.Codec})
	if err != nil {
		return nil, err
	}
	r.Sessions = persistent
	raw.Store = persistent
	if r.Browser, err = session.New(session.Options{Manager: raw, Origin: o.Origin, AllowLocalhost: o.AllowLocalhost}); err != nil {
		return nil, err
	}
	if r.Authentication, err = authentication.New(r.Service, r.Browser); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *Runtime) AccountGrid(size int, detail, edit, create *controller.BoundAction) (*grid.Grid, error) {
	return r.AccountDirectory.Grid(r.Authorizer, size, detail, edit, create)
}

func (r *Runtime) ManagementPermission() string { return r.management }

// Protect installs the matched authentication middleware and endpoint guard.
// API keys are accepted only on explicitly tagged secure routes.
func (r *Runtime) Protect(rt *router.Router) error {
	if r == nil || rt == nil || r.Authentication == nil || r.Browser == nil || r.APIKeys == nil || r.Authorization == nil {
		return auth.ErrConfiguration
	}
	if err := rt.UseMatched(r.Authentication.BrowserOrAPIKeys(r.Browser.Middleware, r.APIKeys)); err != nil {
		return err
	}
	return rt.SetGuard(r.Authorization.EndpointGuard(r.Authentication))
}

// RegisterMaintenance schedules maintenance independently of user interfaces.
// Call once during setup with a registrar such as Server.RegisterJob. Abort
// startup on an error so the host can dispose of any jobs already registered.
func (r *Runtime) RegisterMaintenance(add func(scheduler.JobSpec, scheduler.Task) (scheduler.JobID, error)) error {
	if r == nil || r.AccountAdmin == nil || r.APIKeys == nil || r.Sessions == nil || add == nil {
		return auth.ErrConfiguration
	}
	for _, job := range []struct {
		name     string
		interval time.Duration
		task     scheduler.Task
	}{
		{"API usage retention", 24 * time.Hour, r.APIKeys.PruneUsage},
		{"Inactive accounts", time.Hour, r.AccountAdmin.EnforceInactivity},
		{"Expired sessions", time.Hour, func(ctx context.Context) error {
			_, err := r.Sessions.Cleanup(ctx, 1000)
			return err
		}},
	} {
		if _, err := add(scheduler.JobSpec{Name: job.name, Tags: []string{"auth"}, Schedule: scheduler.Interval(job.interval), Singleton: true}, job.task); err != nil {
			return err
		}
	}
	return nil
}
