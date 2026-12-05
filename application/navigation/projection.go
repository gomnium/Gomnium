// Package navigation projects a principal's frontend routes and capabilities.
// It does not grant access to backend routes or modify policy.
package navigation

import (
	"context"
	"slices"

	"github.com/gomnium/gomnium/application"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/apikey"
	"github.com/gomnium/gomnium/auth/rbac"
)

// PageSource resolves registered routes against currently installed components.
type PageSource interface {
	Pages(context.Context, map[string][]application.Page) (map[string][]application.Page, error)
}

type Projection struct {
	Permissions  []string
	Pages        map[string][]application.Page
	Applications []application.Entry
}

// Project checks the host's requested capabilities and the registry's browser
// grants in one batch. A nil source uses the registry's static pages. Machine
// principals receive only the requested host capabilities.
func Project(ctx context.Context, p auth.Principal, a *rbac.Authorizer, apps *application.Registry, source PageSource, capabilities []string) (Projection, error) {
	if !p.Valid() {
		return Projection{}, rbac.ErrUnauthenticated
	}
	var routes map[string][]application.Page
	keys := slices.Clone(capabilities)
	browser := apps != nil && p.Session().Key.Provider != apikey.Provider
	if browser {
		keys = append(keys, apps.Permissions()...)
		if source != nil {
			var err error
			routes, err = source.Pages(ctx, apps.Pages())
			if err != nil {
				return Projection{}, err
			}
		}
	}
	out, err := authorize(ctx, p, a, keys, routes)
	if err != nil {
		return Projection{}, err
	}
	out.Applications = []application.Entry{}
	if browser {
		if source == nil {
			out.Pages = apps.VisiblePages(out.Permissions)
		}
		// An authorized alias for a permissionless builtin can open the
		// owning application without granting the original route. Use
		// these keys only to project the application list.
		railKeys := slices.Clone(out.Permissions)
		for owner, pages := range out.Pages {
			for _, page := range pages {
				if page.Component != "" && page.ID != page.Component && page.Permission == "" {
					railKeys = append(railKeys, application.PageGrant(owner, page.Component))
				}
			}
		}
		out.Applications = apps.Visible(railKeys)
	}
	return out, nil
}

// VisiblePages filters resolved routes using the same checks as Project.
// Owners are retained even if their only menu links lead into other apps.
func VisiblePages(ctx context.Context, p auth.Principal, a *rbac.Authorizer, routes map[string][]application.Page) (map[string][]application.Page, error) {
	if p.Session().Key.Provider == apikey.Provider {
		return map[string][]application.Page{}, nil
	}
	out, err := authorize(ctx, p, a, nil, routes)
	return out.Pages, err
}

func authorize(ctx context.Context, p auth.Principal, a *rbac.Authorizer, keys []string, routes map[string][]application.Page) (Projection, error) {
	for _, pages := range routes {
		for _, page := range pages {
			if page.Grant != "" {
				keys = append(keys, page.Grant)
			}
			if page.Permission != "" {
				keys = append(keys, page.Permission)
			}
		}
	}
	slices.Sort(keys)
	keys = slices.Compact(keys)
	checks := make([]rbac.Check, len(keys))
	for i, key := range keys {
		checks[i] = rbac.Check{Match: rbac.All, Keys: []string{key}}
	}
	allowed, err := a.CheckMany(ctx, p, checks)
	if err != nil {
		return Projection{}, err
	}
	granted := []string{}
	for i, key := range keys {
		if allowed[i] {
			granted = append(granted, key)
		}
	}
	return Projection{Permissions: granted, Pages: filterPages(routes, granted)}, nil
}

func filterPages(routes map[string][]application.Page, grants []string) map[string][]application.Page {
	allow := make(map[string]bool, len(grants))
	for _, key := range grants {
		allow[key] = true
	}
	out := make(map[string][]application.Page, len(routes))
	for owner, pages := range routes {
		out[owner] = []application.Page{}
		for _, page := range pages {
			if page.Grant != "" && allow[page.Grant] && (page.Permission == "" || allow[page.Permission]) {
				out[owner] = append(out[owner], page)
			}
		}
	}
	return out
}
