package controller

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/gomnium/gomnium/locale"
	"github.com/gomnium/gomnium/router"
)

// Metadata describes an authored Controller, independently of its Go type.
// Public and External permit Locale publication/machine translation only.
// An action must additionally opt in using its own Public/External flags.
// Resource, Navigation and Admin describe intent, never authorization.
type Metadata struct {
	ID             string
	SourceLanguage string
	Title          string
	Subtitle       string
	Description    string
	Menu           string
	Help           string
	Resource       string
	Navigation     string
	Admin          bool
	Public         bool
	External       bool
	Actions        []ActionMetadata
}

// ActionMetadata describes one explicitly authored action. RouteNames are exact,
// fully prefixed Router names. For validated executable associations, use
// NewBindings, Bind, BoundAction.Handle and Bindings.Finalize. Names alone do not
// register routes or establish which handler was installed.
type ActionMetadata struct {
	ID         string
	Label      string
	Help       string
	Resource   string
	Admin      bool
	Public     bool
	External   bool
	RouteNames []string
}

// Descriptor is an immutable, application-owned metadata snapshot. There is no
// global Controller collection. Register LocalizationDescriptors with the same
// locale.Metadata as model and application descriptors, then synchronize once
// with the complete manifest. Nothing here performs database writes.
type Descriptor struct {
	metadata Metadata
	messages []locale.Descriptor
}

var idPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

// NewDescriptor validates stable single-segment IDs and every Locale descriptor.
// Empty optional text is omitted. Duplicate action IDs/route names fail; Locale
// Metadata.Register detects conflicts with all other descriptor producers.
func NewDescriptor(m Metadata) (*Descriptor, error) {
	if !idPattern.MatchString(m.ID) || m.Title == "" || len(m.Actions) > 256 || !validIntent(m.Resource) || !validIntent(m.Navigation) {
		return nil, ErrConfiguration
	}
	m = cloneMetadata(m)
	d := &Descriptor{metadata: m}
	add := func(key, text string, public, external bool) error {
		if text == "" {
			return nil
		}
		entry := locale.Descriptor{Key: "controllers." + m.ID + "." + key, SourceLanguage: m.SourceLanguage, Source: locale.Forms{Other: text}, Origin: locale.Controller, Owner: m.ID, Public: public, External: external}
		if err := entry.Validate(); err != nil {
			return err
		}
		d.messages = append(d.messages, entry)
		return nil
	}
	for _, field := range []struct{ key, value string }{{"title", m.Title}, {"subtitle", m.Subtitle}, {"description", m.Description}, {"menu", m.Menu}, {"help", m.Help}} {
		if err := add(field.key, field.value, m.Public, m.External); err != nil {
			return nil, err
		}
	}
	seen, routes := map[string]bool{}, map[string]bool{}
	for _, a := range m.Actions {
		if !idPattern.MatchString(a.ID) || a.Label == "" || seen[a.ID] || len(a.RouteNames) > 64 || !validIntent(a.Resource) {
			return nil, ErrConfiguration
		}
		seen[a.ID] = true
		if err := add("actions."+a.ID, a.Label, m.Public && a.Public, m.External && a.External); err != nil {
			return nil, err
		}
		if err := add("actions."+a.ID+".help", a.Help, m.Public && a.Public, m.External && a.External); err != nil {
			return nil, err
		}
		for _, name := range a.RouteNames {
			if name == "" || len(name) > 240 || routes[name] {
				return nil, ErrConfiguration
			}
			routes[name] = true
		}
	}
	slices.SortFunc(d.messages, func(a, b locale.Descriptor) int {
		if a.Key < b.Key {
			return -1
		}
		if a.Key > b.Key {
			return 1
		}
		return 0
	})
	return d, nil
}
func cloneMetadata(m Metadata) Metadata {
	m.Actions = slices.Clone(m.Actions)
	for i := range m.Actions {
		m.Actions[i].RouteNames = slices.Clone(m.Actions[i].RouteNames)
	}
	return m
}

// Metadata returns an owned snapshot, including private application metadata.
// Do not serialize it publicly without explicit application filtering/policy.
func (d *Descriptor) Metadata() Metadata { return cloneMetadata(d.metadata) }

// LocalizationDescriptors implements the same descriptor producer convention as
// Gomnium's generated ORM facade. Returned slices are owned copies.
func (d *Descriptor) LocalizationDescriptors() []locale.Descriptor { return slices.Clone(d.messages) }

// Action returns an owned metadata snapshot for one authored action ID.
func (d *Descriptor) Action(id string) (ActionMetadata, bool) {
	for _, a := range d.metadata.Actions {
		if a.ID == id {
			a.RouteNames = slices.Clone(a.RouteNames)
			return a, true
		}
	}
	return ActionMetadata{}, false
}

// ActionRoute associates authored action metadata with existing Router metadata.
// It is for trusted inspection; access policy does not grant action permission.
type ActionRoute struct {
	ActionID string
	Route    router.Route
}

// Routes resolves explicit names through Router, without installing handlers or
// scanning requests. This is name-only inspection, not handler identity validation.
// Use Bindings.Finalize to validate installation by the associated BoundAction,
// then inspect frozen routes here. Private routes are for trusted inspection only.
func (d *Descriptor) Routes(r *router.Router) ([]ActionRoute, error) {
	if d == nil || r == nil {
		return nil, ErrConfiguration
	}
	out := []ActionRoute{}
	for _, a := range d.metadata.Actions {
		for _, name := range a.RouteNames {
			route, err := r.RouteByName(name)
			if err != nil {
				return nil, fmt.Errorf("controller: action %q route: %w", a.ID, err)
			}
			out = append(out, ActionRoute{ActionID: a.ID, Route: route})
		}
	}
	return out, nil
}

func validIntent(s string) bool {
	return len(s) <= 240 && utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}
