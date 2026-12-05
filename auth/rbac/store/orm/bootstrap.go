package orm

import (
	"context"

	"github.com/gomnium/gomnium/auth/rbac"
	"github.com/gomnium/gomnium/auth/rbac/store/orm/models"
	"github.com/google/uuid"
)

// Bootstrap is an explicit one-use OPERATOR capability, never an HTTP handler or
// authentication callback. The operator selects an existing enabled Auth UUID,
// a role key/name and the constructor's exact management permission. It grants
// only that permission; it does not grant application permissions or a bypass.
// The permanent policy marker prevents replay, including after all roles are
// deleted. Recovery from administrative lockout requires an audited operator
// database migration; Bootstrap never resets an existing policy.
func (s *Store) Bootstrap(ctx context.Context, userID uuid.UUID, input rbac.RoleInput) (rbac.Role, error) {
	if !validIDs(userID) || input.Validate() != nil {
		return rbac.Role{}, rbac.ErrInvalid
	}
	var result models.Role
	err := s.transaction(ctx, func(tx *models.Tx) error {
		states, err := lockAccounts(ctx, tx, uuid.Nil, userID)
		if err != nil {
			return err
		}
		if states[userID] != "enabled" {
			return rbac.ErrDenied
		}
		policy, err := s.policy(ctx, tx, true)
		if err != nil {
			return err
		}
		if err := canBootstrap(ctx, tx, policy); err != nil {
			return err
		}
		c := tx.Client()
		result = models.Role{Key: input.Key, Name: input.Name, Description: input.Description}
		if err = result.Create(ctx, c); err != nil {
			return err
		}
		permission := models.Permission{Key: s.management, Description: "Application-selected RBAC administration"}
		if err = permission.Create(ctx, c); err != nil {
			return err
		}
		grant := models.RolePermission{RoleID: result.ID, PermissionID: permission.ID}
		if err = grant.Create(ctx, c); err != nil {
			return err
		}
		assignment := models.UserRole{RoleID: result.ID, UserID: userID}
		if err = assignment.Create(ctx, c); err != nil {
			return err
		}
		policy.ManagementKey = s.management
		return policy.Update(ctx, c, "ManagementKey")
	})
	if err != nil {
		return rbac.Role{}, err
	}
	return roleValue(result), nil
}

// CheckBootstrap is a read-only operator preflight. Bootstrap repeats these
// checks under an exclusive lock before granting any authority.
func (s *Store) CheckBootstrap(ctx context.Context) error {
	return s.transaction(ctx, func(tx *models.Tx) error {
		policy, err := s.policy(ctx, tx, false)
		if err != nil {
			return err
		}
		return canBootstrap(ctx, tx, policy)
	})
}

func canBootstrap(ctx context.Context, tx *models.Tx, policy models.PolicyLock) error {
	if policy.ManagementKey != "" {
		return rbac.ErrInitialized
	}
	c := tx.Client()
	roles, err := c.QueryRole().Count(ctx)
	if err != nil {
		return err
	}
	permissions, err := c.QueryPermission().Count(ctx)
	if err != nil {
		return err
	}
	if roles != 0 || permissions != 0 {
		return rbac.ErrInitialized
	}

	return nil
}
