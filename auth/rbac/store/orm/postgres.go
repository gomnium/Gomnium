package orm

import (
	"context"
	"errors"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/internal/continuity"
	"github.com/gomnium/gomnium/auth/rbac"
	"github.com/gomnium/gomnium/auth/rbac/store/orm/models"
	"github.com/gomnium/gomnium/auth/rbac/store/orm/models/ent"
	"github.com/gomnium/gomnium/auth/rbac/store/orm/models/ent/policylock"
	query "github.com/gomnium/gomnium/orm"
	"github.com/google/uuid"
)

// lockAccounts is the narrow cross-graph security boundary: Auth's model is not
// duplicated in this graph. Shared account row locks serialize with Auth's
// account-first mutations; sorted locking precedes the policy lock. Both stores
// operate on the same database, and receipt validation uses THIS Ent transaction.
func lockAccounts(ctx context.Context, tx *models.Tx, actor, target uuid.UUID) (map[uuid.UUID]string, error) {
	rows, err := tx.Client().QueryContext(ctx, `SELECT id,status FROM public.gomnium_auth_users WHERE id IN ($1,$2) ORDER BY id FOR SHARE`, actor, target)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	states := map[uuid.UUID]string{}
	for rows.Next() {
		var id uuid.UUID
		var status string
		if err = rows.Scan(&id, &status); err != nil {
			return nil, err
		}
		states[id] = status
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if actor != uuid.Nil && states[actor] != "enabled" {
		return nil, rbac.ErrUnauthenticated
	}
	if target != uuid.Nil && states[target] == "" {
		return nil, rbac.ErrNotFound
	}
	return states, nil
}
func lockActor(ctx context.Context, tx *models.Tx, p auth.Principal, target uuid.UUID) error {
	id, err := uuid.Parse(p.User().ID)
	if err != nil || id == uuid.Nil || id.String() != p.User().ID {
		return rbac.ErrUnauthenticated
	}
	if _, err = lockAccounts(ctx, tx, id, target); err != nil {
		return err
	}
	err = continuity.Validate(ctx, tx.Client(), p.Session())
	if errors.Is(err, auth.ErrCredentials) {
		return rbac.ErrUnauthenticated
	}
	return err
}
func (s *Store) policy(ctx context.Context, tx *models.Tx, write bool) (models.PolicyLock, error) {
	q := tx.PolicyLock.Query().Where(policylock.IDEQ(1))
	if write {
		q.ForUpdate()
	} else {
		q.ForShare()
	}
	p, err := q.Only(ctx)
	if ent.IsNotFound(err) {
		return models.PolicyLock{}, rbac.ErrIntegrity
	}
	if err != nil {
		return models.PolicyLock{}, err
	}
	if p.ManagementKey != "" && p.ManagementKey != s.management {
		return models.PolicyLock{}, rbac.ErrConfiguration
	}
	return *models.PolicyLockFromEnt(p, query.Options{}), nil
}
