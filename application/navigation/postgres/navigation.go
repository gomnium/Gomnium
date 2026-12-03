// Package postgres stores custom menu entries targeting registered plugin pages.
package postgres

import (
	"context"
	"database/sql"
	"embed"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/rbac"
	"github.com/gomnium/gomnium/database/migrate"
	"github.com/google/uuid"
	"io/fs"
	"regexp"
	"strings"
)

//go:embed migrations/*
var history embed.FS

func Migrations(db *sql.DB) (*migrate.Runner, error) {
	dir, err := fs.Sub(history, "migrations")
	if err != nil {
		return nil, err
	}
	return migrate.New(db, dir, "gomnium_app_navigation_atlas_revisions", "gomnium_app_navigation")
}

type Entry struct {
	ID         uuid.UUID `json:"id"`
	Title      string    `json:"title"`
	Target     string    `json:"target"`
	Permission string    `json:"permission"`
	Position   int       `json:"position"`
}
type Store struct{ DB *sql.DB }

var pageID = regexp.MustCompile(`^[a-z][a-z0-9-]*/[a-zA-Z0-9_.-]+$`)

func (s Store) List(ctx context.Context) ([]Entry, error) {
	rows, err := s.DB.QueryContext(ctx, "SELECT id,title,target,permission,position FROM public.gomnium_app_navigation ORDER BY position,title,id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Entry{}
	for rows.Next() {
		var e Entry
		if err = rows.Scan(&e.ID, &e.Title, &e.Target, &e.Permission, &e.Position); err != nil {
			return nil, err
		}
		list = append(list, e)
	}
	return list, rows.Err()
}
func (s Store) Save(ctx context.Context, e Entry) error {
	e.Title = strings.TrimSpace(e.Title)
	if e.Title == "" || len(e.Title) > 120 || len(e.Target) > 256 || !pageID.MatchString(e.Target) || (e.Permission != "" && rbac.ValidatePermission(e.Permission) != nil) {
		return rbac.ErrInvalid
	}
	if e.ID == uuid.Nil {
		_, err := s.DB.ExecContext(ctx, "INSERT INTO public.gomnium_app_navigation(id,title,target,permission,position) VALUES($1,$2,$3,$4,$5)", uuid.New(), e.Title, e.Target, e.Permission, e.Position)
		return err
	}
	r, err := s.DB.ExecContext(ctx, "UPDATE public.gomnium_app_navigation SET title=$2,target=$3,permission=$4,position=$5 WHERE id=$1", e.ID, e.Title, e.Target, e.Permission, e.Position)
	if err != nil {
		return err
	}
	n, err := r.RowsAffected()
	if err == nil && n == 0 {
		return rbac.ErrNotFound
	}
	return err
}
func (s Store) Remove(ctx context.Context, id uuid.UUID) error {
	_, err := s.DB.ExecContext(ctx, "DELETE FROM public.gomnium_app_navigation WHERE id=$1", id)
	return err
}
func (s Store) Visible(ctx context.Context, p auth.Principal, a *rbac.Authorizer) ([]Entry, error) {
	list, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	checks := []rbac.Check{}
	for _, e := range list {
		if e.Permission != "" {
			checks = append(checks, rbac.Check{Match: rbac.All, Keys: []string{e.Permission}})
		}
	}
	var ok []bool
	if len(checks) > 0 {
		ok, err = a.CheckMany(ctx, p, checks)
		if err != nil {
			return nil, err
		}
	}
	out := []Entry{}
	i := 0
	for _, e := range list {
		if e.Permission != "" {
			allowed := ok[i]
			i++
			if !allowed {
				continue
			}
		}
		out = append(out, e)
	}
	return out, nil
}
