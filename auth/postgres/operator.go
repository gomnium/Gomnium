package postgres

import (
	"context"
	"errors"
	"strings"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/rbac"
	"github.com/google/uuid"
)

// EnsureLocalAccount is a trusted operator capability. It verifies an existing
// credential or creates a local user without permissions. It never resets
// passwords. Do not expose it as an HTTP handler or call it during sign-in.
func (r *Runtime) EnsureLocalAccount(ctx context.Context, credentials auth.Credentials) (auth.User, error) {
	login := credentials.Identifier
	if login == "" || strings.TrimSpace(login) != login || len(login) > 512 || strings.ContainsAny(login, "\x00\r\n") || len(credentials.Password) < 15 || len(credentials.Password) > 1024 {
		return auth.User{}, auth.ErrCredentials
	}
	if r == nil || r.Accounts == nil || r.Local == nil {
		return auth.User{}, auth.ErrConfiguration
	}
	user, _, err := r.Accounts.Credential(ctx, login)
	if errors.Is(err, auth.ErrUnknownIdentity) {
		hash, e := r.Local.Hash(ctx, credentials.Password)
		if e != nil {
			return auth.User{}, e
		}
		user, err = r.Accounts.CreateLocal(ctx, login, hash)
	}
	if err != nil {
		return auth.User{}, err
	}
	claims, err := r.Local.Verify(ctx, credentials)
	if err != nil {
		return auth.User{}, err
	}
	if user.Disabled || claims.Key != (auth.Key{Provider: "local", Issuer: "local", Subject: user.ID}) {
		return auth.User{}, auth.ErrCredentials
	}
	return user, nil
}

// BootstrapLocal is for one-time operator provisioning only. The policy store
// checks again under lock. A failed bootstrap may leave an unprivileged account
// that can be verified with the same credentials on retry.
func (r *Runtime) BootstrapLocal(ctx context.Context, credentials auth.Credentials, role rbac.RoleInput) error {
	if r == nil || r.PolicyStore == nil {
		return auth.ErrConfiguration
	}
	if err := role.Validate(); err != nil {
		return err
	}
	if err := r.PolicyStore.CheckBootstrap(ctx); err != nil {
		return err
	}
	user, err := r.EnsureLocalAccount(ctx, credentials)
	if err != nil {
		return err
	}
	id, err := uuid.Parse(user.ID)
	if err != nil {
		return auth.ErrCredentials
	}
	_, err = r.PolicyStore.Bootstrap(ctx, id, role)
	return err
}
