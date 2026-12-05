package server

import (
	"maps"
	"slices"
)

// DatabaseNames lists initialized pools, including injected resources.
// The sorted copy contains no provider options or connection credentials.
func (s *Server) DatabaseNames() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Sorted(maps.Keys(s.dbs))
}

// CacheNames lists initialized caches, including injected resources.
func (s *Server) CacheNames() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Sorted(maps.Keys(s.caches))
}
