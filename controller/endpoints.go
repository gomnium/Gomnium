package controller

import (
	"slices"

	"github.com/gomnium/gomnium/locale"
	"github.com/gomnium/gomnium/router"
)

// Endpoint declares one named action and its native router registration.
// Handler-specific middleware remains explicit. Permissions in Route alone
// describe a grant to the catalog and do not install a guard.
type Endpoint struct {
	ID, Label, Method, Path string
	Handler                 Func
	Route                   router.RouteOptions
	Options                 []Option
}

// Endpoints uses the same declarations for the controller descriptor and mounts.
// Use Bindings directly if an action has multiple routes.
type Endpoints []Endpoint

func (e Endpoint) name(owner string) string {
	if e.Route.Name != "" {
		return e.Route.Name
	}
	return owner + "." + e.ID
}

// Descriptor qualifies endpoint names for the group used by Register.
// Pass nil for the router root. Explicit route names are relative to the group.
func (es Endpoints) Descriptor(meta Metadata, group *router.Group) (*Descriptor, error) {
	meta.Actions = slices.Clone(meta.Actions)
	for _, e := range es {
		meta.Actions = append(meta.Actions, ActionMetadata{ID: e.ID, Label: e.Label, RouteNames: []string{group.FullName(e.name(meta.ID))}})
	}
	return NewDescriptor(meta)
}

// Register binds to an existing collection. Finalize only after every module
// has registered its routes. Discard the router if registration fails.
func (es Endpoints) Register(b *Bindings, group *router.Group, owner string, defaults ...Option) (map[string]*BoundAction, error) {
	bound := make(map[string]*BoundAction, len(es))
	for _, e := range es {
		a, err := b.Bind(owner, e.ID, e.Handler, append(slices.Clone(defaults), e.Options...)...)
		if err != nil {
			return nil, err
		}
		options := e.Route
		options.Name = e.name(owner)
		if err = a.Handle(group, e.Method, e.Path, options); err != nil {
			return nil, err
		}
		bound[e.ID] = a
	}
	return bound, nil
}

// Mount creates a module's bindings. It does not finalize the router.
func (es Endpoints) Mount(r *router.Router, g *router.Group, meta Metadata, defaults ...Option) (*Bindings, map[string]*BoundAction, error) {
	b, actions, err := (Manifest{{Metadata: meta, Endpoints: es}}).Mount(r, g, defaults...)
	return b, actions[meta.ID], err
}

// Manifest describes a collection of controllers mounted in the same group.
type Manifest []Definition

type Definition struct {
	Metadata  Metadata
	Endpoints Endpoints
}

// Actions indexes installed bindings by controller and action ID.
type Actions map[string]map[string]*BoundAction

func (m Manifest) Mount(r *router.Router, group *router.Group, defaults ...Option) (*Bindings, Actions, error) {
	ds := make([]*Descriptor, 0, len(m))
	for _, def := range m {
		d, err := def.Endpoints.Descriptor(def.Metadata, group)
		if err != nil {
			return nil, nil, err
		}
		ds = append(ds, d)
	}
	b, err := NewBindings(r, ds...)
	if err != nil {
		return nil, nil, err
	}
	actions := Actions{}
	for _, def := range m {
		id := def.Metadata.ID
		if actions[id], err = def.Endpoints.Register(b, group, id, defaults...); err != nil {
			return nil, nil, err
		}
	}
	return b, actions, nil
}

// StrictJSON rejects unknown input fields and requires explicit responses.
// A zero limit retains the configured controller default.
func StrictJSON(limit int64) Option {
	return func(o *Options) error {
		o.RejectUnknownFields = true
		o.StrictResponse = true
		if limit != 0 {
			o.MaxBodyBytes = limit
		}
		return nil
	}
}

// LocalizationDescriptors returns the catalog contributed by these controllers.
func (b *Bindings) LocalizationDescriptors() []locale.Descriptor {
	var out []locale.Descriptor
	for _, d := range b.descriptors {
		out = append(out, d.LocalizationDescriptors()...)
	}
	return out
}
