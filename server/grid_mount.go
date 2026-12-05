package server

import (
	"errors"

	"github.com/gomnium/gomnium/controller"
	"github.com/gomnium/gomnium/grid"
	"github.com/gomnium/gomnium/router"
)

// MountGrids registers a module that implements the standard per-view schema,
// query and record transport. The returned callback runs after all mounts.
// The application explicitly chooses the prefix, tags, permissions and models.
// Custom DTOs can use controller.Endpoints and RegisterGrid without opting in.
func (s *Server) MountGrids(prefix string, options router.GroupOptions, defs controller.Manifest,
	build func(controller.Actions) ([]*grid.Grid, error)) (func() error, error) {
	if build == nil {
		return nil, errors.New("grid mount and builder required")
	}
	group, err := s.Router().SecureGroup(prefix, options)
	if err != nil {
		return nil, err
	}
	b, actions, err := defs.Mount(s.Router(), group, controller.StrictJSON(0))
	if err != nil {
		return nil, err
	}
	return func() error {
		if _, err := b.Finalize(); err != nil {
			return err
		}
		grids, err := build(actions)
		if err != nil {
			return err
		}
		if err := s.RegisterLocaleMetadata(b.LocalizationDescriptors()...); err != nil {
			return err
		}
		for _, g := range grids {
			if g == nil {
				return errors.New("nil grid in application module")
			}
			s.RegisterGrid(g)
			if err := s.RegisterLocaleMetadata(g.LocalizationDescriptors()...); err != nil {
				return err
			}
			s.mu.RLock()
			apps := s.applications
			s.mu.RUnlock()
			if apps != nil {
				if err := apps.RegisterGridViews(g.KeyFormat()); err != nil {
					return err
				}
			}
		}
		return nil
	}, nil
}
