package postgres

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/gomnium/gomnium/application"
	"github.com/gomnium/gomnium/auth/rbac"
	"github.com/google/uuid"
)

type FrontendRoute struct {
	App       string `json:"app"`
	ID        string `json:"id"`
	Component string `json:"component"`
	Title     string `json:"title"`
	Path      string `json:"path"`
	Grant     string `json:"grant"`
	Builtin   bool   `json:"builtin"`
}

var cleanPath = regexp.MustCompile(`^/[a-z0-9_-]+(/[a-z0-9_-]+)+$`)

func pageGrant(app, id string) string {
	return application.PageGrant(app, id)
}

func insertPageNavigation(ctx context.Context, tx *sql.Tx, app string, index int, p application.Page) error {
	position := p.MenuPosition
	if position == 0 {
		position = (index + 1) * 10
	}
	if p.MenuSection != "" {
		if _, err := tx.ExecContext(ctx, "INSERT INTO public.gomnium_app_navigation(id,owner,kind,title,title_key,target,position) VALUES($1,$2,'heading',$3,$4,'',$5)", uuid.New(), app, p.MenuSection, p.MenuSectionKey, position-1); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO public.gomnium_app_navigation(id,owner,title,title_key,icon,target,position) VALUES($1,$2,$3,$4,$5,$6,$7)", uuid.New(), app, p.Title, p.MenuTitleKey, p.MenuIcon, app+"/"+p.ID, position); err != nil {
		return err
	}
	return nil
}

// SyncPages imports newly installed pages and copies their previous visibility grants once.
func (s Store) SyncPages(ctx context.Context, declared map[string][]application.Page) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, app := range slices.Sorted(maps.Keys(declared)) {
		if app == application.StandalonePages {
			continue
		}
		for index, p := range declared[app] {
			key := pageGrant(app, p.ID)
			res, err := tx.ExecContext(ctx, `INSERT INTO public.gomnium_frontend_routes(application,id,component,title,path,grant_key,builtin) VALUES($1,$2,$2,$3,$4,$5,true) ON CONFLICT(application,id) DO NOTHING`, app, p.ID, p.Title, "/"+app+"/"+strings.ReplaceAll(p.ID, ".", "/"), key)
			if err != nil {
				return err
			}
			n, err := res.RowsAffected()
			if err != nil {
				return err
			}
			seed, err := tx.ExecContext(ctx, "INSERT INTO public.gomnium_navigation_seeds(page) VALUES($1) ON CONFLICT DO NOTHING", app+"/"+p.ID)
			if err != nil {
				return err
			}
			added, err := seed.RowsAffected()
			if err != nil {
				return err
			}
			if added > 0 {
				if err := insertPageNavigation(ctx, tx, app, index, p); err != nil {
					return err
				}
			}
			if n == 0 {
				continue
			}
			id := uuid.New()
			if _, err = tx.ExecContext(ctx, `INSERT INTO public.gomnium_rbac_permissions(id,key,description) VALUES($1,$2,$3)`, id, key, "Open "+p.Title); err != nil {
				return err
			}
			initial := p.InitialPermission
			if initial == "" {
				initial = p.Permission
			}
			if _, err = tx.ExecContext(ctx, `INSERT INTO public.gomnium_rbac_role_permissions(id,role_id,permission_id) SELECT gen_random_uuid(),g.role_id,$1 FROM public.gomnium_rbac_role_permissions g JOIN public.gomnium_rbac_permissions p ON p.id=g.permission_id WHERE p.key=$2`, id, initial); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// Standalone files are relative to the frontend bundle. Only explicitly saved routes are published.
var pageFile = regexp.MustCompile(`^pages/([A-Za-z0-9_-]+/)*[A-Za-z0-9_-]+(\.vue|\.page\.ts)$`)

func componentPage(declared map[string][]application.Page, app, id string) (application.Page, bool) {
	if app == application.StandalonePages && len(id) <= 256 && pageFile.MatchString(id) {
		return application.Page{ID: id}, true
	}
	if app == application.StandalonePages && strings.HasPrefix(id, "grid:") {
		target, file, custom := strings.Cut(id, "|")
		if custom && (len(id) > 256 || !pageFile.MatchString(file)) {
			return application.Page{}, false
		}
		id = target
	}
	for _, p := range declared[app] {
		if p.ID == id {
			return p, true
		}
	}
	return application.Page{}, false
}

// Pages ignores stale mappings for plugins or components that have been uninstalled.
func (s Store) Pages(ctx context.Context, declared map[string][]application.Page) (map[string][]application.Page, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT application,id,component,title,path,grant_key,builtin FROM public.gomnium_frontend_routes ORDER BY application,title,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	pages := map[string][]application.Page{}
	for app := range declared {
		pages[app] = []application.Page{}
	}
	for rows.Next() {
		var r FrontendRoute
		if err := rows.Scan(&r.App, &r.ID, &r.Component, &r.Title, &r.Path, &r.Grant, &r.Builtin); err != nil {
			return nil, err
		}
		p, ok := componentPage(declared, r.App, r.Component)
		if !ok {
			continue
		}
		p.CustomTitle = !r.Builtin || r.Title != p.Title
		p.ID, p.Title, p.Path, p.Component, p.Grant, p.Builtin = r.ID, r.Title, r.Path, r.Component, r.Grant, r.Builtin
		pages[r.App] = append(pages[r.App], p)
	}
	return pages, rows.Err()
}

func validPagePath(app, path string) bool {
	if app == application.StandalonePages {
		// Keep independent pages outside API, asset, and plugin route namespaces.
		return strings.HasPrefix(path, "/pages/") && cleanPath.MatchString(path)
	}
	return cleanPath.MatchString(path) && strings.HasPrefix(path, "/"+app+"/") && !strings.HasPrefix(path, "/"+app+"/shortcut/")
}

func (s Store) SavePage(ctx context.Context, declared map[string][]application.Page, r FrontendRoute) error {
	r.Title = strings.TrimSpace(r.Title)
	if _, ok := componentPage(declared, r.App, r.Component); !ok || !validPagePath(r.App, r.Path) || len(r.Path) > 256 || r.Title == "" || len(r.Title) > 120 {
		return rbac.ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if r.ID == "" {
		r.ID = "route-" + uuid.NewString()
		key := pageGrant(r.App, r.ID)
		_, err = tx.ExecContext(ctx, `INSERT INTO public.gomnium_frontend_routes(application,id,component,title,path,grant_key,builtin) VALUES($1,$2,$3,$4,$5,$6,false)`, r.App, r.ID, r.Component, r.Title, r.Path, key)
		if err == nil {
			_, err = tx.ExecContext(ctx, `INSERT INTO public.gomnium_rbac_permissions(id,key,description) VALUES($1,$2,$3)`, uuid.New(), key, "Open "+r.Title)
		}
	} else {
		var res sql.Result
		res, err = tx.ExecContext(ctx, `UPDATE public.gomnium_frontend_routes SET title=$3,path=$4,component=$5 WHERE application=$1 AND id=$2 AND (NOT builtin OR component=$5)`, r.App, r.ID, r.Title, r.Path, r.Component)
		if err == nil {
			n, e := res.RowsAffected()
			if e != nil {
				return e
			}
			if n == 0 {
				return rbac.ErrNotFound
			}
		}
	}
	if err != nil {
		var state interface{ SQLState() string }
		if errors.As(err, &state) && state.SQLState() == "23505" {
			return rbac.ErrConflict
		}
		return err
	}
	return tx.Commit()
}
