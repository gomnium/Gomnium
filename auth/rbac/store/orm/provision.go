package orm

import (
	"context"
	"database/sql"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/rbac"
	"github.com/gomnium/gomnium/auth/rbac/store/orm/models"
	"github.com/google/uuid"
)

// AccountWriter writes a newly allocated account in the active policy transaction.
type AccountWriter interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

// ProvisionWithRole couples trusted account creation and the initial role assignment.
// The writer must insert a new account with the supplied ID. A failure at either
// step rolls back both. The normal management grant and actor receipt are required.
func (s *Store) ProvisionWithRole(ctx context.Context, actor auth.Principal, roleID uuid.UUID, provision func(AccountWriter, uuid.UUID) error) (uuid.UUID, error) {
	if roleID == uuid.Nil || provision == nil {
		return uuid.Nil, rbac.ErrInvalid
	}
	userID, err := uuid.NewRandom()
	if err != nil {
		return uuid.Nil, rbac.ErrUnavailable
	}
	err = s.admin(ctx, actor, uuid.Nil, func(c *models.Client) error {
		if _, e := role(ctx, c, roleID); e != nil {
			return e
		}
		if e := provision(c, userID); e != nil {
			return e
		}
		assignment := models.UserRole{UserID: userID, RoleID: roleID}
		return assignment.Create(ctx, c)
	})
	if err != nil {
		return uuid.Nil, err
	}
	return userID, nil
}
