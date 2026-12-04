package postgres

import (
	"context"
	"database/sql"
	"errors"
	"github.com/gomnium/gomnium/auth/rbac"
	"github.com/google/uuid"
	"slices"
	"strings"
)

type DrawerSettings struct {
	Title    string `json:"title"`
	Icon     string `json:"icon"`
	Position int    `json:"position"`
}

type DrawerChange struct {
	Before *DrawerSettings `json:"before"`
	After  DrawerSettings  `json:"after"`
}

func (s Store) Drawers(ctx context.Context) (map[string]DrawerSettings, error) {
	rows, err := s.DB.QueryContext(ctx, "SELECT owner,title,icon,position FROM public.gomnium_navigation_drawers")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string]DrawerSettings{}
	for rows.Next() {
		var owner string
		var d DrawerSettings
		if err := rows.Scan(&owner, &d.Title, &d.Icon, &d.Position); err != nil {
			return nil, err
		}
		result[owner] = d
	}
	return result, rows.Err()
}

func saveSettings(ctx context.Context, tx *sql.Tx, owner string, change DrawerChange) error {
	d := change.After
	d.Title = strings.TrimSpace(d.Title)
	if d.Title == "" || len([]rune(d.Title)) > 120 || len(d.Icon) > 256 || d.Position < 0 || d.Position > 2147483647 {
		return rbac.ErrInvalid
	}
	var current DrawerSettings
	err := tx.QueryRowContext(ctx, "SELECT title,icon,position FROM public.gomnium_navigation_drawers WHERE owner=$1", owner).Scan(&current.Title, &current.Icon, &current.Position)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if (err == nil && (change.Before == nil || *change.Before != current)) || (err != nil && change.Before != nil) {
		return rbac.ErrConflict
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO public.gomnium_navigation_drawers(owner,title,icon,position) VALUES($1,$2,$3,$4)
    ON CONFLICT(owner) DO UPDATE SET title=EXCLUDED.title, icon=EXCLUDED.icon, position=EXCLUDED.position`, owner, d.Title, d.Icon, d.Position)
	return err
}

// SaveDrawer compares the editor snapshot under the same lock used by single-entry moves.
func (s Store) SaveDrawer(ctx context.Context, owner string, base, next []Entry, settings ...DrawerChange) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "LOCK TABLE public.gomnium_app_navigation IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		return err
	}
	if len(settings) > 0 {
		if err = saveSettings(ctx, tx, owner, settings[0]); err != nil {
			return err
		}
	}
	current, err := listEntries(ctx, tx)
	if err != nil {
		return err
	}
	current = slices.DeleteFunc(current, func(e Entry) bool { return e.Owner != owner })
	same := func(a, b Entry) bool {
		return a.ID == b.ID && a.Kind == b.Kind && a.Owner == b.Owner && a.Title == b.Title && a.Icon == b.Icon && a.Target == b.Target && a.Position == b.Position && ((a.Parent == nil && b.Parent == nil) || (a.Parent != nil && b.Parent != nil && *a.Parent == *b.Parent))
	}
	if !slices.EqualFunc(current, base, same) {
		return rbac.ErrConflict
	}
	old := map[uuid.UUID]Entry{}
	for _, e := range current {
		old[e.ID] = e
	}
	// The editor sends parents before children. This also excludes cycles and absent parents.
	groups := map[uuid.UUID]bool{}
	seen := map[uuid.UUID]bool{}
	for i := range next {
		e := &next[i]
		e.Title = strings.TrimSpace(e.Title)
		if e.Owner != owner || e.ID == uuid.Nil || seen[e.ID] || (e.Parent != nil && !groups[*e.Parent]) || !validEntry(*e) {
			return rbac.ErrInvalid
		}
		seen[e.ID] = true
		groups[e.ID] = e.Kind == "group"
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM public.gomnium_app_navigation WHERE owner=$1", owner); err != nil {
		return err
	}
	for _, e := range next {
		prev := old[e.ID]
		key := ""
		if prev.Title == e.Title {
			key = prev.TitleKey
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO public.gomnium_app_navigation(id,owner,parent_id,kind,title,title_key,icon,target,position,permission) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, e.ID, owner, e.Parent, e.Kind, e.Title, key, e.Icon, e.Target, e.Position, prev.Permission)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
