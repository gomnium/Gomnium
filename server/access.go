package server

import (
	"maps"
	"slices"

	"github.com/gomnium/gomnium/application"
)

// PermissionReferences inventories the mounted actions and fields even on
// installations that have never run a demo seed. Page and endpoint grants
// have their own registration and first-install behavior.
func (s *Server) PermissionReferences() []string {
	keys := map[string]bool{}
	s.mu.RLock()
	if apps := s.applications; apps != nil {
		for _, k := range apps.Permissions() {
			keys[k] = true
		}
		for id, pages := range apps.Pages() {
			for _, p := range pages {
				delete(keys, application.PageGrant(id, p.ID))
				keys[p.InitialPermission] = true
			}
		}
	}
	s.mu.RUnlock()
	for _, r := range s.Router().Routes() {
		keys[r.InitialPermission] = true
		for _, k := range r.Permissions {
			keys[k] = true
		}
	}
	for _, m := range s.GridPermissionMappings() {
		keys[m.Permission] = true
	}
	delete(keys, "")
	return slices.Sorted(maps.Keys(keys))
}
