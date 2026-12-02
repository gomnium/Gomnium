// Package security isolates dialect capabilities required by Auth's transaction
// protocol. It owns no pool, begins no transaction and performs no migration.
package security

import (
	"context"
	"time"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/store/orm/models"
	"github.com/google/uuid"
)

// Capabilities must preserve account-first locks and the receipt composite key.
// Mutation methods accept the caller's actual ORM transaction, never a SQL pool.
// Adding another dialect requires implementing and verifying this entire contract.
type Capabilities interface {
	LockUser(context.Context, *models.Tx, uuid.UUID) error
	PutIdentity(context.Context, *models.Tx, uuid.UUID, auth.Claims) error
	UpgradeHash(context.Context, *models.Tx, uuid.UUID, string, string) error
	Record(context.Context, *models.Tx, string, auth.Key, time.Time) error
	Validate(context.Context, *models.Tx, auth.SessionRecord) error
	Cleanup(context.Context, *models.Client, int) (int64, error)
	SafeError(error) error
}

// Select fails closed; selecting a SQL driver alone cannot establish security
// capabilities. PostgreSQL is the only implemented v1 dialect.
func Select(name string) (Capabilities, error) {
	if name != "postgres" {
		return nil, auth.ErrConfiguration
	}
	return postgres{}, nil
}
