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
	Drawer   *DrawerSettings `json:"drawerSettings,omitempty"`
	Owner    string          `json:"owner"`
	Kind     string          `json:"kind"`
	Icon     string          `json:"icon,omitempty"`
	TitleKey string          `json:"titleKey,omitempty"`
	Parent   *uuid.UUID      `json:"parent,omitempty"`

	ID         uuid.UUID `json:"id"`
	Title      string    `json:"title"`
	Target     string    `json:"target"`
	Permission string    `json:"-"` // Legacy store filter. Drawer visibility follows frontend route grants.
	Position   int       `json:"position"`
}
type Store struct{ DB *sql.DB }

var pageID = regexp.MustCompile(`^(_frontend|[a-z][a-z0-9-]*)/[a-zA-Z0-9_.-]+$`)

func (s Store) List(ctx context.Context) ([]Entry, error) {
	return listEntries(ctx, s.DB)
}
func listEntries(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}) ([]Entry, error) {
	rows, err := q.QueryContext(ctx, "SELECT id,title,target,permission,position,owner,kind,icon,parent_id,title_key FROM public.gomnium_app_navigation ORDER BY position,title,id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Entry{}
	for rows.Next() {
		var e Entry
		if err = rows.Scan(&e.ID, &e.Title, &e.Target, &e.Permission, &e.Position, &e.Owner, &e.Kind, &e.Icon, &e.Parent, &e.TitleKey); err != nil {
			return nil, err
		}
		list = append(list, e)
	}
	return list, rows.Err()
}
func (s Store) Save(ctx context.Context, e Entry) error {
	e.Title = strings.TrimSpace(e.Title)
	if e.Kind == "" {
		e.Kind = "link"
	}
	if e.Owner == "" {
		e.Owner, _, _ = strings.Cut(e.Target, "/")
	}
	if !validEntry(e) {
		return rbac.ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Serialize structural edits so concurrent moves cannot form a parent cycle.
	if _, err = tx.ExecContext(ctx, "LOCK TABLE public.gomnium_app_navigation IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		return err
	}
	if e.Parent != nil {
		var valid bool
		err = tx.QueryRowContext(ctx, `WITH RECURSIVE ancestors AS (SELECT id,parent_id FROM public.gomnium_app_navigation WHERE id=$1 AND owner=$2 AND kind='group' UNION SELECT p.id,p.parent_id FROM public.gomnium_app_navigation p JOIN ancestors a ON p.id=a.parent_id) SELECT EXISTS(SELECT FROM ancestors) AND NOT EXISTS(SELECT FROM ancestors WHERE id=$3)`, e.Parent, e.Owner, e.ID).Scan(&valid)
		if err != nil {
			return err
		}
		if !valid {
			return rbac.ErrInvalid
		}
	}
	if e.ID == uuid.Nil {
		_, err = tx.ExecContext(ctx, `INSERT INTO public.gomnium_app_navigation(id,title,target,permission,position,owner,kind,icon,parent_id) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, uuid.New(), e.Title, e.Target, e.Permission, e.Position, e.Owner, e.Kind, e.Icon, e.Parent)
		if err != nil {
			return err
		}
		return tx.Commit()
	}
	var children bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM public.gomnium_app_navigation WHERE parent_id=$1 AND (owner!=$2 OR $3!='group'))", e.ID, e.Owner, e.Kind).Scan(&children); err != nil {
		return err
	}
	if children {
		return rbac.ErrConflict
	}
	r, err := tx.ExecContext(ctx, `UPDATE public.gomnium_app_navigation SET title_key=CASE WHEN title=$2 THEN title_key ELSE '' END,title=$2,target=$3,permission=$4,position=$5,owner=$6,kind=$7,icon=$8,parent_id=$9 WHERE id=$1`, e.ID, e.Title, e.Target, e.Permission, e.Position, e.Owner, e.Kind, e.Icon, e.Parent)
	if err != nil {
		return err
	}
	n, err := r.RowsAffected()
	if err == nil && n == 0 {
		return rbac.ErrNotFound
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}
func (s Store) Remove(ctx context.Context, id uuid.UUID) error {
	_, err := s.DB.ExecContext(ctx, "DELETE FROM public.gomnium_app_navigation WHERE id=$1", id)
	if state, ok := err.(interface{ SQLState() string }); ok && state.SQLState() == "23503" {
		return rbac.ErrConflict
	}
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

func validEntry(e Entry) bool {
	if e.Owner == "" || (e.Kind != "divider" && e.Title == "") || len(e.Title) > 120 || len(e.Icon) > 256 || len(e.Target) > 256 || (e.Permission != "" && rbac.ValidatePermission(e.Permission) != nil) {
		return false
	}
	switch e.Kind {
	case "link":
		if !pageID.MatchString(e.Target) {
			return false
		}
	case "group":
		if e.Target != "" && !pageID.MatchString(e.Target) {
			return false
		}
	case "heading", "divider":
		if e.Target != "" {
			return false
		}
	default:
		return false
	}
	return true
}
