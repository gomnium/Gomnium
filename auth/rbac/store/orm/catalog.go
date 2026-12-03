package orm

import (
	"context"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/rbac"
	"github.com/gomnium/gomnium/auth/rbac/store/orm/models"
	"github.com/google/uuid"
)

type Catalog struct {
	Roles       []rbac.Role               `json:"roles"`
	Permissions []rbac.Permission         `json:"permissions"`
	Grants      map[uuid.UUID][]uuid.UUID `json:"grants"`
}

func (s *Store) Catalog(ctx context.Context, p auth.Principal) (Catalog, error) {
	result := Catalog{Roles: []rbac.Role{}, Permissions: []rbac.Permission{}, Grants: map[uuid.UUID][]uuid.UUID{}}
	err := s.admin(ctx, p, uuid.Nil, func(c *models.Client) error {
		roles, err := c.QueryRole().All(ctx)
		if err != nil {
			return err
		}
		perms, err := c.QueryPermission().All(ctx)
		if err != nil {
			return err
		}
		grants, err := c.QueryRolePermission().All(ctx)
		if err != nil {
			return err
		}
		for _, r := range roles {
			result.Roles = append(result.Roles, roleValue(r))
		}
		for _, v := range perms {
			result.Permissions = append(result.Permissions, permissionValue(v))
		}
		for _, g := range grants {
			result.Grants[g.RoleID] = append(result.Grants[g.RoleID], g.PermissionID)
		}
		return nil
	})
	return result, err
}
