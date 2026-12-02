package rbac_test

import (
	"context"
	"database/sql"
	"net/http"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/middleware/authentication"
	authorization "github.com/gomnium/gomnium/auth/middleware/rbac"
	"github.com/gomnium/gomnium/auth/rbac"
	rbacorm "github.com/gomnium/gomnium/auth/rbac/store/orm"
	"github.com/gomnium/gomnium/auth/session"
	authorm "github.com/gomnium/gomnium/auth/store/orm"
	"github.com/gomnium/gomnium/router"
	"github.com/gomnium/gomnium/router/stdlib"
	"github.com/google/uuid"
)

// Complete compile-checked wiring; the application supplies configured dependencies.
func configure(pool *sql.DB, service *auth.Service, sessions *session.Manager, handler http.Handler) (http.Handler, error) {
	policyStore, err := rbacorm.New(rbacorm.Options{DB: pool, Dialect: "postgres", ManagementPermission: "policy:manage"})
	if err != nil {
		return nil, err
	}
	authorizer, err := rbac.New(policyStore)
	if err != nil {
		return nil, err
	}
	authenticationAdapter, err := authentication.New(service, sessions)
	if err != nil {
		return nil, err
	}
	permissions, err := authorization.New(authorizer)
	if err != nil {
		return nil, err
	}
	r, err := router.New("stdlib", stdlib.Options{})
	if err != nil {
		return nil, err
	}
	if err = r.Use(authenticationAdapter.Middleware); err != nil {
		return nil, err
	}
	if err = r.SetGuard(authenticationAdapter); err != nil {
		return nil, err
	}
	api, err := r.SecureGroup("/api")
	if err != nil {
		return nil, err
	}
	v1, err := api.Group("/v1")
	if err != nil {
		return nil, err
	}
	if err = v1.GET("/shipments", handler, router.RouteOptions{Middleware: []router.Middleware{permissions.Require("shipments:read")}}); err != nil {
		return nil, err
	}
	compiled, err := r.Finalize()
	if err != nil {
		return nil, err
	}
	return sessions.Middleware(compiled), nil
}

// Deployment and operator work is explicit and separate from configure/login.
func migrate(ctx context.Context, pool *sql.DB) error {
	accounts, err := authorm.Migrations(pool)
	if err != nil {
		return err
	}
	if _, err = accounts.Up(ctx); err != nil {
		return err
	}
	policy, err := rbacorm.Migrations(pool)
	if err != nil {
		return err
	}
	_, err = policy.Up(ctx)
	return err
}
func bootstrap(ctx context.Context, s *rbacorm.Store, selectedAuthUUID uuid.UUID) error {
	_, err := s.Bootstrap(ctx, selectedAuthUUID, rbac.RoleInput{Key: "policy-operators", Name: "Policy operators"})
	return err
}
func provision(ctx context.Context, s *rbacorm.Store, operator auth.Principal, userID uuid.UUID) error {
	permission, err := s.CreatePermission(ctx, operator, "shipments:read", "Read shipments")
	if err != nil {
		return err
	}
	role, err := s.CreateRole(ctx, operator, rbac.RoleInput{Key: "dispatch", Name: "Dispatch operators"})
	if err != nil {
		return err
	}
	if err = s.GrantPermission(ctx, operator, role.ID, permission.ID); err != nil {
		return err
	}
	return s.AssignRole(ctx, operator, userID, role.ID)
}
func authorize(ctx context.Context, authorizer *rbac.Authorizer, principal auth.Principal) error {
	allowed, err := authorizer.CheckAll(ctx, principal, "shipments:read", "shipments:update")
	if err != nil {
		return err
	}
	if !allowed {
		return rbac.ErrDenied
	}
	return nil
}
