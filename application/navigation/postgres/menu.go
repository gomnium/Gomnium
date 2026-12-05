package postgres

import (
	"context"
	"strings"

	"github.com/gomnium/gomnium/application"
	"github.com/gomnium/gomnium/application/navigation"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/apikey"
	"github.com/gomnium/gomnium/auth/rbac"
)

// Menu resolves configured drawers independently of an editor plugin. It
// authorizes each target through its page grant and any component permission.
func (s Store) Menu(ctx context.Context, p auth.Principal, a *rbac.Authorizer, declared map[string][]application.Page) ([]Entry, error) {
	if !p.Valid() {
		return nil, rbac.ErrUnauthenticated
	}
	if p.Session().Key.Provider == apikey.Provider {
		return []Entry{}, nil
	}
	pages, err := s.Pages(ctx, declared)
	if err != nil {
		return nil, err
	}
	visible, err := navigation.VisiblePages(ctx, p, a, pages)
	if err != nil {
		return nil, err
	}
	entries, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	drawers, err := s.Drawers(ctx)
	if err != nil {
		return nil, err
	}
	return projectMenu(visible, entries, drawers), nil
}

func projectMenu(visible map[string][]application.Page, entries []Entry, drawers map[string]DrawerSettings) []Entry {
	targets := make(map[string]bool)
	for owner, pages := range visible {
		for _, page := range pages {
			targets[owner+"/"+page.ID] = true
		}
	}
	attached := make(map[string]bool)
	out := make([]Entry, 0, len(entries))
	for _, e := range entries {
		d, hasSettings := drawers[e.Owner]
		if _, installed := visible[e.Owner]; !installed && e.Owner != application.StandalonePages && !(hasSettings && strings.HasPrefix(e.Owner, "_drawer-")) {
			continue
		}
		if !targets[e.Target] {
			if e.Kind == "link" {
				continue
			}
			e.Target = "" // Preserve groups with authorized descendants.
		}
		if hasSettings && !attached[e.Owner] {
			e.Drawer = &d
			attached[e.Owner] = true
		}
		out = append(out, e)
	}
	return out
}
