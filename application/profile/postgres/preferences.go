// Package postgres persists self-service preferences by the authenticated account ID.
package postgres

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"github.com/gomnium/gomnium/application/profile"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/database/migrate"
	pg "github.com/gomnium/gomnium/database/postgres"
	"io/fs"
)

//go:embed migrations/*.sql migrations/atlas.sum
var history embed.FS

func Migrations(db *sql.DB) (*migrate.Runner, error) {
	dir, err := fs.Sub(history, "migrations")
	if err != nil {
		return nil, err
	}
	return migrate.New(db, dir, "gomnium_app_preferences_atlas_revisions", "gomnium_app_user_preferences")
}

type Store struct{ db *sql.DB }

func New(db *sql.DB) (*Store, error) {
	if db == nil {
		return nil, auth.ErrConfiguration
	}
	return &Store{db: db}, nil
}
func (s *Store) Read(ctx context.Context, p auth.Principal) (profile.Preferences, error) {
	if !p.Valid() {
		return profile.Preferences{}, auth.ErrCredentials
	}
	v := profile.Preferences{DateFormat: "locale"}
	err := s.db.QueryRowContext(ctx, `SELECT language,date_format FROM public.gomnium_app_user_preferences WHERE user_id=$1`, p.User().ID).Scan(&v.Language, &v.DateFormat)
	if errors.Is(err, sql.ErrNoRows) {
		return v, nil
	}
	return v, pg.SafeError(err)
}
func (s *Store) Save(ctx context.Context, p auth.Principal, v profile.Preferences, languages []string) error {
	if !p.Valid() {
		return auth.ErrCredentials
	}
	if err := v.Validate(languages); err != nil {
		return err
	}
	if v.DateFormat == "" {
		v.DateFormat = "locale"
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO public.gomnium_app_user_preferences(user_id,language,date_format) VALUES($1,$2,$3)
 ON CONFLICT(user_id) DO UPDATE SET language=EXCLUDED.language,date_format=EXCLUDED.date_format`, p.User().ID, v.Language, v.DateFormat)
	return pg.SafeError(err)
}
