// Package orm persists RBAC through generated Gomnium ORM facades and actual Ent
// transactions. PostgreSQL is the only supported v1 dialect. Every decision reads
// authoritative policy; no permissions are copied into sessions or cached.
package orm

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/rbac"
	"github.com/gomnium/gomnium/auth/rbac/store/orm/models"
	"github.com/gomnium/gomnium/auth/rbac/store/orm/models/ent"
	"github.com/gomnium/gomnium/database"
	"github.com/gomnium/gomnium/database/postgres"
	query "github.com/gomnium/gomnium/orm"
	"github.com/google/uuid"
)

// Options borrows an application-owned pool. ManagementPermission is an exact
// application-selected permission required for EVERY administrative operation.
// It must agree across instances and with the permanently bootstrapped policy.
type Options struct {
	DB                            *sql.DB
	Dialect, ManagementPermission string
}

// Store is safe for concurrent use. It owns no pool, worker or global state.
// Raw model clients are trusted persistence capabilities, never user-facing APIs.
type Store struct {
	client     *models.Client
	management string
}

var _ rbac.Store = (*Store)(nil)

// New validates dependencies without connecting, migrating or bootstrapping.
func New(o Options) (*Store, error) {
	if o.DB == nil || o.Dialect != "postgres" || rbac.ValidatePermission(o.ManagementPermission) != nil {
		return nil, rbac.ErrConfiguration
	}
	c, err := models.NewClient(o.DB, o.Dialect)
	if err != nil {
		return nil, rbac.ErrConfiguration
	}
	return &Store{c, o.ManagementPermission}, nil
}

// Limits bound policy inspection and evaluation. Overflow fails closed. These
// are v1 policy limits, not pagination that silently truncates granted authority.
const (
	MaxRoles       = 4096
	MaxPermissions = 4096
	MaxUserRoles   = 256
)

func failure(err error) error {
	if err == nil {
		return nil
	}
	for _, e := range []error{rbac.ErrConfiguration, rbac.ErrUnauthenticated, rbac.ErrDenied, rbac.ErrInvalid, rbac.ErrNotFound, rbac.ErrConflict, rbac.ErrCycle, rbac.ErrInitialized, rbac.ErrIntegrity, rbac.ErrLimit} {
		if errors.Is(err, e) {
			return e
		}
	}
	if errors.Is(err, query.ErrNotFound) || ent.IsNotFound(err) {
		return rbac.ErrNotFound
	}
	if ent.IsConstraintError(err) {
		return rbac.ErrConflict
	}
	safe := postgres.SafeError(err)
	if errors.Is(safe, database.ErrConflict) {
		return rbac.ErrConflict
	}
	return errors.Join(rbac.ErrUnavailable, safe)
}
func (s *Store) transaction(ctx context.Context, fn func(*models.Tx) error) error {
	if s == nil || s.client == nil {
		return rbac.ErrConfiguration
	}
	tx, err := s.client.Begin(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return failure(err)
	}
	defer func() { _ = tx.Rollback() }()
	if err = fn(tx); err != nil {
		// Preserve safe operation and rollback failure categories without exposing SQL.
		return errors.Join(failure(err), failure(tx.Rollback()))
	}
	return failure(tx.Commit())
}
func roleValue(r models.Role) rbac.Role {
	return rbac.Role{ID: r.ID, Key: r.Key, Name: r.Name, Description: r.Description, ParentID: query.ClonePtr(r.ParentID), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}
func permissionValue(p models.Permission) rbac.Permission {
	return rbac.Permission{ID: p.ID, Key: p.Key, Description: p.Description}
}
func role(ctx context.Context, c *models.Client, id uuid.UUID) (models.Role, error) {
	return c.QueryRole().Where(query.Eq("ID", id)).First(ctx)
}
func permission(ctx context.Context, c *models.Client, id uuid.UUID) (models.Permission, error) {
	return c.QueryPermission().Where(query.Eq("ID", id)).First(ctx)
}
func validIDs(ids ...uuid.UUID) bool {
	for _, id := range ids {
		if id == uuid.Nil {
			return false
		}
	}
	return true
}

// access runs after account and policy locks. The complete bounded hierarchy is
// read under the shared policy lock; a concurrent reparent/revocation cannot mix
// old and new ancestry or grants. Unexpected corruption always fails closed.
func access(ctx context.Context, c *models.Client, user uuid.UUID) (rbac.Access, error) {
	var result rbac.Access
	assignments, err := c.QueryUserRole().Where(query.Eq("UserID", user)).Limit(MaxUserRoles + 1).All(ctx)
	if err != nil {
		return result, err
	}
	if len(assignments) > MaxUserRoles {
		return result, rbac.ErrLimit
	}
	if len(assignments) == 0 {
		return result, nil
	}
	roles, err := c.QueryRole().Limit(MaxRoles + 1).All(ctx)
	if err != nil {
		return result, err
	}
	if len(roles) > MaxRoles {
		return result, rbac.ErrLimit
	}
	byID := make(map[uuid.UUID]models.Role, len(roles))
	for _, r := range roles {
		byID[r.ID] = r
	}
	effective := map[uuid.UUID]bool{}
	for _, a := range assignments {
		direct, ok := byID[a.RoleID]
		if !ok {
			return result, rbac.ErrIntegrity
		}
		result.AssignedRoles = append(result.AssignedRoles, roleValue(direct))
		path := map[uuid.UUID]bool{}
		for id := a.RoleID; id != uuid.Nil; {
			if path[id] {
				return result, rbac.ErrIntegrity
			}
			path[id] = true
			r, ok := byID[id]
			if !ok {
				return result, rbac.ErrIntegrity
			}
			effective[id] = true
			id = uuid.Nil
			if r.ParentID != nil {
				id = *r.ParentID
				if id == uuid.Nil {
					return result, rbac.ErrIntegrity
				}
			}
		}
	}
	ids := make([]uuid.UUID, 0, len(effective))
	for id := range effective {
		ids = append(ids, id)
		result.EffectiveRoles = append(result.EffectiveRoles, roleValue(byID[id]))
	}
	permissions, err := c.QueryPermission().Where(query.Has("Grants", query.In("RoleID", ids...))).Limit(MaxPermissions + 1).All(ctx)
	if err != nil {
		return result, err
	}
	if len(permissions) > MaxPermissions {
		return result, rbac.ErrLimit
	}
	for _, p := range permissions {
		if rbac.ValidatePermission(p.Key) != nil {
			return result, rbac.ErrIntegrity
		}
		result.Permissions = append(result.Permissions, permissionValue(p))
	}
	slices.SortFunc(result.AssignedRoles, func(a, b rbac.Role) int { return compare(a.Key, b.Key) })
	slices.SortFunc(result.EffectiveRoles, func(a, b rbac.Role) int { return compare(a.Key, b.Key) })
	slices.SortFunc(result.Permissions, func(a, b rbac.Permission) int { return compare(a.Key, b.Key) })
	return result, nil
}
func compare(a, b string) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

// Check revalidates Auth receipt continuity and evaluates current grants. A denied
// permission is false,nil; an invalidated principal is ErrUnauthenticated.
func (s *Store) Check(ctx context.Context, p auth.Principal, match rbac.Match, keys []string) (bool, error) {
	if !rbac.ValidPrincipal(p) {
		return false, rbac.ErrUnauthenticated
	}
	if err := rbac.ValidateRequest(match, keys); err != nil {
		return false, err
	}
	if len(keys) == 0 {
		return false, nil
	}
	decisions, err := s.CheckMany(ctx, p, []rbac.Check{{Match: match, Keys: keys}})
	if err != nil {
		return false, err
	}
	return decisions[0], nil
}

// CheckMany preserves the existing account-first receipt and shared policy locks.
// Effective inherited/multiple-role grants are loaded once in this actual Ent
// transaction. Concurrent policy/account mutations serialize on the same locks.
func (s *Store) CheckMany(ctx context.Context, p auth.Principal, checks []rbac.Check) ([]bool, error) {
	if !rbac.ValidPrincipal(p) {
		return nil, rbac.ErrUnauthenticated
	}
	if err := rbac.ValidateChecks(checks); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	decisions := make([]bool, len(checks))
	if len(checks) == 0 {
		return decisions, nil
	}
	err := s.transaction(ctx, func(tx *models.Tx) error {
		if err := lockActor(ctx, tx, p, uuid.Nil); err != nil {
			return err
		}
		policy, err := s.policy(ctx, tx, false)
		if err != nil {
			return err
		}
		if policy.ManagementKey == "" {
			return nil
		}
		current, err := access(ctx, tx.Client(), uuid.MustParse(p.User().ID))
		if err != nil {
			return err
		}
		decisions, err = rbac.Decide(checks, current.Permissions)
		return err
	})
	if err != nil {
		return nil, err
	}
	return decisions, nil
}

func (s *Store) admin(ctx context.Context, p auth.Principal, target uuid.UUID, fn func(*models.Client) error) error {
	if !rbac.ValidPrincipal(p) {
		return rbac.ErrUnauthenticated
	}
	return s.transaction(ctx, func(tx *models.Tx) error {
		if err := lockActor(ctx, tx, p, target); err != nil {
			return err
		}
		policy, err := s.policy(ctx, tx, true)
		if err != nil {
			return err
		}
		if policy.ManagementKey == "" {
			return rbac.ErrDenied
		}
		current, err := access(ctx, tx.Client(), uuid.MustParse(p.User().ID))
		if err != nil {
			return err
		}
		if !rbac.Allows(rbac.All, []string{s.management}, current.Permissions) {
			return rbac.ErrDenied
		}
		return fn(tx.Client())
	})
}

// Inspect requires the configured management permission even when inspecting
// oneself. Target IDs identify subjects, never evidence of administrative power.
func (s *Store) Inspect(ctx context.Context, p auth.Principal, userID uuid.UUID) (rbac.Access, error) {
	var result rbac.Access
	if !validIDs(userID) {
		return result, rbac.ErrInvalid
	}
	err := s.admin(ctx, p, userID, func(c *models.Client) error { var err error; result, err = access(ctx, c, userID); return err })
	if err != nil {
		return rbac.Access{}, err
	}
	return result, nil
}

// CreateRole creates an unassigned role with no permissions or parent.
func (s *Store) CreateRole(ctx context.Context, p auth.Principal, input rbac.RoleInput) (rbac.Role, error) {
	var result models.Role
	if err := input.Validate(); err != nil {
		return rbac.Role{}, err
	}
	err := s.admin(ctx, p, uuid.Nil, func(c *models.Client) error {
		count, err := c.QueryRole().Count(ctx)
		if err != nil {
			return err
		}
		if count >= MaxRoles {
			return rbac.ErrLimit
		}
		result = models.Role{Key: input.Key, Name: input.Name, Description: input.Description}
		return result.Create(ctx, c)
	})
	if err != nil {
		return rbac.Role{}, err
	}
	return roleValue(result), nil
}

// UpdateRole changes display metadata only. Stable keys cannot be renamed.
func (s *Store) UpdateRole(ctx context.Context, p auth.Principal, id uuid.UUID, name, description string) error {
	if !validIDs(id) || (rbac.RoleInput{Key: "valid", Name: name, Description: description}).Validate() != nil {
		return rbac.ErrInvalid
	}
	return s.admin(ctx, p, uuid.Nil, func(c *models.Client) error {
		r, err := role(ctx, c, id)
		if err != nil {
			return err
		}
		r.Name = name
		r.Description = description
		r.UpdatedAt = time.Now().UTC()
		return r.Update(ctx, c, "Name", "Description", "UpdatedAt")
	})
}

// DeleteRole atomically revokes direct assignments/grants and detaches children.
// Children retain their own grants; they never implicitly adopt the grandparent.
func (s *Store) DeleteRole(ctx context.Context, p auth.Principal, id uuid.UUID) error {
	if !validIDs(id) {
		return rbac.ErrInvalid
	}
	return s.admin(ctx, p, uuid.Nil, func(c *models.Client) error {
		r, err := role(ctx, c, id)
		if err != nil {
			return err
		}
		children, err := c.QueryRole().Where(query.Eq("ParentID", id)).Limit(MaxRoles + 1).All(ctx)
		if err != nil {
			return err
		}
		if len(children) > MaxRoles {
			return rbac.ErrLimit
		}
		for _, child := range children {
			child.ParentID = nil
			child.UpdatedAt = time.Now().UTC()
			if err = child.Update(ctx, c, "ParentID", "UpdatedAt"); err != nil {
				return err
			}
		}
		// A role may belong to arbitrarily many users; delete in bounded batches.
		const batch = 256
		for {
			assignments, err := c.QueryUserRole().Where(query.Eq("RoleID", id)).Limit(batch).All(ctx)
			if err != nil {
				return err
			}
			for _, a := range assignments {
				if err = a.Delete(ctx, c); err != nil {
					return err
				}
			}
			if len(assignments) < batch {
				break
			}
		}
		for {
			grants, err := c.QueryRolePermission().Where(query.Eq("RoleID", id)).Limit(batch).All(ctx)
			if err != nil {
				return err
			}
			for _, g := range grants {
				if err = g.Delete(ctx, c); err != nil {
					return err
				}
			}
			if len(grants) < batch {
				break
			}
		}
		return r.Delete(ctx, c)
	})
}

// CreatePermission registers an exact permission definition without any grant.
func (s *Store) CreatePermission(ctx context.Context, p auth.Principal, key, description string) (rbac.Permission, error) {
	if rbac.ValidatePermission(key) != nil || rbac.ValidateDescription(description) != nil {
		return rbac.Permission{}, rbac.ErrInvalid
	}
	var result models.Permission
	err := s.admin(ctx, p, uuid.Nil, func(c *models.Client) error {
		count, err := c.QueryPermission().Count(ctx)
		if err != nil {
			return err
		}
		if count >= MaxPermissions {
			return rbac.ErrLimit
		}
		result = models.Permission{Key: key, Description: description}
		return result.Create(ctx, c)
	})
	if err != nil {
		return rbac.Permission{}, err
	}
	return permissionValue(result), nil
}

// AssignRole assigns a role to an existing Auth user. Disabled users remain denied. Duplicate grants
// return ErrConflict. Account locks precede the exclusive policy lock.
func (s *Store) AssignRole(ctx context.Context, p auth.Principal, userID, roleID uuid.UUID) error {
	if !validIDs(userID, roleID) {
		return rbac.ErrInvalid
	}
	return s.admin(ctx, p, userID, func(c *models.Client) error {
		if _, err := role(ctx, c, roleID); err != nil {
			return err
		}
		count, err := c.QueryUserRole().Where(query.Eq("UserID", userID)).Count(ctx)
		if err != nil {
			return err
		}
		if count >= MaxUserRoles {
			return rbac.ErrLimit
		}
		a := models.UserRole{UserID: userID, RoleID: roleID}
		return a.Create(ctx, c)
	})
}

// RevokeRole removes an exact direct assignment. A role inherited through another
// assignment can still supply the same permissions; grants combine by union.
func (s *Store) RevokeRole(ctx context.Context, p auth.Principal, userID, roleID uuid.UUID) error {
	if !validIDs(userID, roleID) {
		return rbac.ErrInvalid
	}
	return s.admin(ctx, p, userID, func(c *models.Client) error {
		a, err := c.QueryUserRole().Where(query.Eq("UserID", userID), query.Eq("RoleID", roleID)).First(ctx)
		if err != nil {
			return err
		}
		return a.Delete(ctx, c)
	})
}

// GrantPermission adds a validated, unique role/permission association.
func (s *Store) GrantPermission(ctx context.Context, p auth.Principal, roleID, permissionID uuid.UUID) error {
	if !validIDs(roleID, permissionID) {
		return rbac.ErrInvalid
	}
	return s.admin(ctx, p, uuid.Nil, func(c *models.Client) error {
		if _, err := role(ctx, c, roleID); err != nil {
			return err
		}
		if _, err := permission(ctx, c, permissionID); err != nil {
			return err
		}
		grant := models.RolePermission{RoleID: roleID, PermissionID: permissionID}
		return grant.Create(ctx, c)
	})
}

// RevokePermission removes one direct grant; other roles may still grant it.
func (s *Store) RevokePermission(ctx context.Context, p auth.Principal, roleID, permissionID uuid.UUID) error {
	if !validIDs(roleID, permissionID) {
		return rbac.ErrInvalid
	}
	return s.admin(ctx, p, uuid.Nil, func(c *models.Client) error {
		g, err := c.QueryRolePermission().Where(query.Eq("RoleID", roleID), query.Eq("PermissionID", permissionID)).First(ctx)
		if err != nil {
			return err
		}
		return g.Delete(ctx, c)
	})
}

// SetParent replaces the single optional parent; uuid.Nil removes it. The
// exclusive policy lock serializes all hierarchy writes across processes, so
// concurrent valid-looking edits cannot combine into a cycle.
func (s *Store) SetParent(ctx context.Context, p auth.Principal, id, parentID uuid.UUID) error {
	if !validIDs(id) {
		return rbac.ErrInvalid
	}
	if id == parentID {
		return rbac.ErrCycle
	}
	return s.admin(ctx, p, uuid.Nil, func(c *models.Client) error {
		r, err := role(ctx, c, id)
		if err != nil {
			return err
		}
		seen := map[uuid.UUID]bool{id: true}
		for next := parentID; next != uuid.Nil; {
			if seen[next] {
				return rbac.ErrCycle
			}
			seen[next] = true
			ancestor, err := role(ctx, c, next)
			if err != nil {
				return err
			}
			next = uuid.Nil
			if ancestor.ParentID != nil {
				next = *ancestor.ParentID
			}
			if len(seen) > MaxRoles {
				return rbac.ErrLimit
			}
		}
		r.ParentID = nil
		if parentID != uuid.Nil {
			r.ParentID = &parentID
		}
		r.UpdatedAt = time.Now().UTC()
		return r.Update(ctx, c, "ParentID", "UpdatedAt")
	})
}
