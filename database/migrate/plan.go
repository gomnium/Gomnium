package migrate

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/gomnium/gomnium/database"
)

// Factory constructs one independent migration history without touching the database.
type Factory func(*sql.DB) (*Runner, error)

// Plan preserves the order selected by the host. Each history keeps its own
// ledger and transaction. A plan never combines SQL files or renumbers versions.
type Plan []*Runner

func NewPlan(db *sql.DB, histories ...Factory) (Plan, error) {
	if db == nil {
		return nil, database.ErrConfiguration
	}
	plan := make(Plan, 0, len(histories))
	seen := map[string]bool{}
	for _, factory := range histories {
		if factory == nil {
			return nil, database.ErrConfiguration
		}
		r, err := factory(db)
		if err != nil {
			return nil, err
		}
		if r == nil || r.db != db || seen[r.history] {
			return nil, database.ErrConfiguration
		}
		seen[r.history] = true
		plan = append(plan, r)
	}
	return plan, nil
}

// Up applies histories in order. On failure earlier histories may have advanced.
func (p Plan) Up(ctx context.Context) ([]string, error) {
	var versions []string
	for _, r := range p {
		if r == nil {
			return versions, database.ErrConfiguration
		}
		applied, err := r.Up(ctx)
		if err != nil {
			return versions, fmt.Errorf("migrate %s: %w", r.history, err)
		}
		versions = append(versions, applied...)
	}
	return versions, nil
}

// CheckReady verifies every history without applying changes.
func (p Plan) CheckReady(ctx context.Context) error {
	for _, r := range p {
		if r == nil {
			return database.ErrConfiguration
		}
		if err := r.CheckReady(ctx); err != nil {
			return fmt.Errorf("check %s: %w", r.history, err)
		}
	}
	return nil
}
