// Package application composes optional, compiled-in applications at startup.
package application

import (
	"fmt"
	"regexp"
	"slices"
)

// Entry identifies a plugin and the contract shared by its backend and frontend.
type Entry struct {
	ID  string `json:"id"`
	API int    `json:"api"`
}

// Plugin mounts its routes first. The optional finish callback runs after all
// mounts, so controller bindings may freeze routing and validate references.
type Plugin struct {
	Entry
	AnyPermission []string
	// ActionPermissions are projected to compatible clients for actions inside
	// a visible application. They do not make the application visible.
	ActionPermissions []string
	Mount             func() (finish func() error, err error)
}

type Registry struct{ enabled []Plugin }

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
func (r *Registry) Mount() error {
	type pending struct {
		id     string
		finish func() error
	}
	var finishes []pending
	for _, p := range r.enabled {
		finish, err := p.Mount()
		if err != nil {
			return fmt.Errorf("mount plugin %s: %w", p.ID, err)
		}
		if finish != nil {
			finishes = append(finishes, pending{p.ID, finish})
		}
	}
	for _, p := range finishes {
		if err := p.finish(); err != nil {
			return fmt.Errorf("finish plugin %s: %w", p.id, err)
		}
	}
	return nil
}

// Permissions returns the permission keys needed to project the rail.
func (r *Registry) Permissions() []string {
	var keys []string
	for _, p := range r.enabled {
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
		if len(p.AnyPermission) == 0 || slices.ContainsFunc(p.AnyPermission, func(k string) bool { return slices.Contains(granted, k) }) {
			entries = append(entries, p.Entry)
		}
	}
	return entries
}
