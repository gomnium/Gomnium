// Package application composes optional, compiled-in applications at startup.
package application

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"github.com/gomnium/gomnium/auth/rbac"
	"github.com/gomnium/gomnium/locale"
	"github.com/gomnium/gomnium/router"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// Entry identifies a plugin and the contract shared by its backend and frontend.
type Entry struct {
	ID  string `json:"id"`
	API int    `json:"api"`
}

// Plugin mounts its routes first. The optional finish callback runs after all
// mounts, so controller bindings may freeze routing and validate references.
type Page struct {
	// InitialPermission seeds the frontend route grant on first registration only.
	InitialPermission string        `json:"-"`
	MenuSection       string        `json:"-"`
	MenuSectionKey    string        `json:"-"`
	MenuTitleKey      string        `json:"-"`
	MenuIcon          string        `json:"-"`
	MenuPosition      int           `json:"-"`
	GridResource      *GridResource `json:"gridResource,omitempty"`
	CustomTitle       bool          `json:"customTitle,omitempty"`
	Path              string        `json:"path,omitempty"`
	Component         string        `json:"component,omitempty"`
	Grant             string        `json:"grant,omitempty"`
	Builtin           bool          `json:"builtin,omitempty"`
	ID                string        `json:"id"`
	Title             string        `json:"title"`
	Permission        string        `json:"permission"`
	Grid              string        `json:"grid,omitempty"`
}

// PageGrant identifies a frontend route independently of its component and actions.
func PageGrant(app, id string) string {
	h := sha256.Sum256([]byte(app + "/" + id))
	return "page:r" + hex.EncodeToString(h[:24])
}

func (p Page) accessKey(app string) string {
	if p.Permission != "" {
		return p.Permission
	}
	return PageGrant(app, p.ID)
}

type Plugin struct {
	ApplicationOwned bool
	Permissions      map[string]string // Permission key to description contributed by the plugin.
	Pages            []Page
	Entry
	AnyPermission []string
	// ActionPermissions are projected to compatible clients for actions inside
	// a visible application. They do not make the application visible.
	ActionPermissions []string
	ImportLocales     func(*locale.State) error
	Mount             func() (finish func() error, err error)
}

// StandalonePages is the catalog namespace for browser pages without a plugin.
const StandalonePages = "_frontend"

type Registry struct {
	enabled    []Plugin
	components []Page
	gridPages  []Page
	gridViews  map[string]gridViews
}

// SetFrontendComponents registers bundled views before mounting the application.
func (r *Registry) SetFrontendComponents(ids []string) error {
	pages := make([]Page, 0, len(ids))
	slices.Sort(ids)
	for i, id := range ids {
		if !validID.MatchString(id) || (i > 0 && ids[i-1] == id) {
			return fmt.Errorf("invalid frontend component %q", id)
		}
		pages = append(pages, Page{ID: id, Title: id})
	}
	r.components = pages
	return nil
}

var validID = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// New validates the complete selection before any mount callback runs.
// An empty enabled list produces an empty host. Order is the navigation order.
func New(enabled []string, installed ...Plugin) (*Registry, error) {
	byID := make(map[string]Plugin, len(installed))
	for _, p := range installed {
		if !validID.MatchString(p.ID) || p.API < 1 || p.Mount == nil {
			return nil, fmt.Errorf("invalid application plugin %q", p.ID)
		}
		if _, ok := byID[p.ID]; ok {
			return nil, fmt.Errorf("duplicate installed plugin %q", p.ID)
		}
		p.Permissions = maps.Clone(p.Permissions)
		for key, description := range p.Permissions {
			if rbac.ValidatePermission(key) != nil || strings.TrimSpace(description) == "" || rbac.ValidateDescription(description) != nil {
				return nil, fmt.Errorf("invalid permission definition %q", key)
			}
		}
		p.Pages = slices.Clone(p.Pages)
		seenPages := map[string]bool{}
		for _, page := range p.Pages {
			if page.ID == "" || page.Title == "" || seenPages[page.ID] || (page.Permission != "" && rbac.ValidatePermission(page.Permission) != nil) || (page.InitialPermission != "" && rbac.ValidatePermission(page.InitialPermission) != nil) {
				return nil, fmt.Errorf("invalid page %q in %s", page.ID, p.ID)
			}
			seenPages[page.ID] = true
		}
		p.AnyPermission = slices.Clone(p.AnyPermission)
		p.ActionPermissions = slices.Clone(p.ActionPermissions)
		byID[p.ID] = p
	}
	r := &Registry{}
	for _, id := range enabled {
		p, ok := byID[id]
		if !ok {
			return nil, fmt.Errorf("unknown or repeated enabled plugin %q", id)
		}
		r.enabled = append(r.enabled, p)
		delete(byID, id)
	}
	return r, nil
}

// Mount is called once on a new host. A failed setup must discard the host.
func (r *Registry) Mount() error { return r.MountWithRouter(nil) }

// MountWithRouter records the owning plugin on endpoints added during mount and finish.
func (r *Registry) MountWithRouter(rt *router.Router) error {
	run := func(id string, register func() error) error {
		if rt == nil {
			return register()
		}
		return rt.RegisterForApplication(id, register)
	}
	type pending struct {
		id     string
		finish func() error
	}
	var finishes []pending
	for _, p := range r.enabled {
		var finish func() error
		err := run(p.ID, func() error {
			var err error
			finish, err = p.Mount()
			return err
		})
		if err != nil {
			return fmt.Errorf("mount plugin %s: %w", p.ID, err)
		}
		if finish != nil {
			finishes = append(finishes, pending{p.ID, finish})
		}
	}
	for _, p := range finishes {
		if err := run(p.id, p.finish); err != nil {
			return fmt.Errorf("finish plugin %s: %w", p.id, err)
		}
	}
	if rt != nil {
		r.gridPages = standardGridPages(rt.Routes(), r.gridViews)
	}
	return nil
}

// ApplicationModules lists enabled drawers provided by the host application.
func (r *Registry) ApplicationModules() []string {
	var ids []string
	for _, p := range r.enabled {
		if p.ApplicationOwned {
			ids = append(ids, p.ID)
		}
	}
	return ids
}

// Permissions returns the permission keys needed to project the rail.
func (r *Registry) Permissions() []string {
	var keys []string
	for _, p := range r.enabled {
		for key := range p.Permissions {
			keys = append(keys, key)
		}
		for _, page := range p.Pages {
			keys = append(keys, page.accessKey(p.ID))
		}
		keys = append(keys, p.AnyPermission...)
		keys = append(keys, p.ActionPermissions...)
	}
	slices.Sort(keys)
	return slices.Compact(keys)
}

// Visible projects the enabled list. Route authorization remains the plugin's responsibility.
func (r *Registry) Visible(granted []string) []Entry {
	entries := []Entry{}
	for _, p := range r.enabled {
		if slices.ContainsFunc(p.Pages, func(page Page) bool { return slices.Contains(granted, page.accessKey(p.ID)) }) || len(p.AnyPermission) == 0 || slices.ContainsFunc(p.AnyPermission, func(k string) bool { return slices.Contains(granted, k) }) {
			entries = append(entries, p.Entry)
		}
	}
	return entries
}

// PermissionDefinitions returns the definitions contributed by enabled plugins.
func (r *Registry) PermissionDefinitions() (map[string]string, error) {
	out := map[string]string{}
	for _, p := range r.enabled {
		for key, description := range p.Permissions {
			if existing, ok := out[key]; ok && existing != description {
				return nil, fmt.Errorf("conflicting descriptions for %q", key)
			}
			out[key] = description
		}
	}
	return out, nil
}

// Pages lists the declared frontend routes of enabled plugins.
func (r *Registry) Pages() map[string][]Page {
	out := map[string][]Page{}
	if len(r.components)+len(r.gridPages) > 0 {
		out[StandalonePages] = append(slices.Clone(r.components), r.gridPages...)
	}
	for _, p := range r.enabled {
		if len(p.Pages) > 0 {
			out[p.ID] = slices.Clone(p.Pages)
		}
	}
	resources := make(map[string]*GridResource, len(r.gridPages))
	for _, p := range r.gridPages {
		resources[p.Grid] = p.GridResource
	}
	for _, pages := range out {
		for i := range pages {
			g := pages[i].GridResource
			if g == nil {
				g = resources[pages[i].Grid]
			}
			pages[i].GridResource = g.clone()
		}
	}
	return out
}
func (r *Registry) VisiblePages(granted []string) map[string][]Page {
	out := r.Pages()
	delete(out, StandalonePages)
	for id, pages := range out {
		out[id] = slices.DeleteFunc(pages, func(page Page) bool { return !slices.Contains(granted, page.accessKey(id)) })
	}
	return out
}

// ImportLocales contributes the bundled languages of enabled plugins to the startup catalog.
func (r *Registry) ImportLocales(state *locale.State) error {
	for _, p := range r.enabled {
		if p.ImportLocales != nil {
			if err := p.ImportLocales(state); err != nil {
				return fmt.Errorf("plugin %s locales: %w", p.ID, err)
			}
		}
	}
	return nil
}
