package controller

import (
	"fmt"
	"net/http"
	"slices"
	"sync"

	"github.com/gomnium/gomnium/locale"
	"github.com/gomnium/gomnium/router"
)

// Bindings explicitly couples authored action IDs, typed functions and native
// Router registrations. It owns no matcher or dispatch table. Use one collection
// for all executable descriptors on a Router and serve only its Finalize result.
// Configure the Router serially while registering bindings: the existing Router
// API exposes appended route snapshots, not handler identities or group owners.
// Returned finalized handlers are immutable and safe for concurrent requests.
// Do not copy Bindings; dependencies and middleware remain application-owned.
type Bindings struct {
	mu          sync.Mutex
	router      *router.Router
	adapter     *Adapter
	descriptors []*Descriptor
	actions     map[actionKey]*BoundAction
	freezing    bool
	handler     http.Handler
	failure     error
}

type actionKey struct{ controller, action string }

// BoundAction associates one authored action ID with exactly one constructed
// handler. Handle may install it on multiple declared routes, but Bind may be
// called only once per Controller/action pair. Do not copy BoundAction.
// No Go function identity is inferred.
type BoundAction struct {
	controllerID string

	owner   *Bindings
	action  ActionMetadata
	handler http.HandlerFunc
	routes  []router.Route
}

// NewBindings uses default Controller configuration. Application configuration
// can instead create bindings with Adapter.NewBindings. Registration performs no
// HTTP requests, metadata publication, Locale synchronization or permission grants.
func NewBindings(r *router.Router, descriptors ...*Descriptor) (*Bindings, error) {
	return (&Adapter{}).NewBindings(r, descriptors...)
}

// NewBindings snapshots an explicit descriptor manifest. Duplicate Controller IDs
// or route-name declarations conflict, including otherwise equal definitions.
func (a *Adapter) NewBindings(r *router.Router, descriptors ...*Descriptor) (*Bindings, error) {
	if r == nil || len(descriptors) == 0 {
		return nil, invalid("bindings require Router and descriptors")
	}
	adapter, err := a.With()
	if err != nil {
		return nil, err
	}
	ids, names := map[string]bool{}, map[string]bool{}
	messages := 0
	for _, d := range descriptors {
		if d == nil || d.metadata.ID == "" {
			return nil, invalid("nil or uninitialized Descriptor")
		}
		if ids[d.metadata.ID] {
			return nil, invalid("duplicate Controller ID")
		}
		ids[d.metadata.ID] = true
		messages += len(d.messages)
		if messages > locale.MaxMessages {
			return nil, locale.ErrLimit
		}
		for _, action := range d.metadata.Actions {
			for _, name := range action.RouteNames {
				if names[name] {
					return nil, invalid("conflicting route-name declarations")
				}
				names[name] = true
			}
		}
	}
	return &Bindings{router: r, adapter: adapter, descriptors: slices.Clone(descriptors), actions: map[actionKey]*BoundAction{}}, nil
}

func (b *Bindings) writable() error {
	if b.router == nil || b.adapter == nil {
		return invalid("uninitialized Bindings")
	}
	if b.freezing || b.handler != nil {
		return ErrFinalized
	}
	return b.failure
}

// Bind constructs one checked action and fixes its authored identity. Duplicate
// IDs and conflicting WithMetadata options fail without replacing an existing
// binding. Binding a semantically wrong Go method to an ID is an application
// declaration error that cannot be detected without inferring function meaning.
func (b *Bindings) Bind(controllerID, actionID string, fn Func, options ...Option) (*BoundAction, error) {
	if b == nil {
		return nil, invalid("nil Bindings")
	}
	key := actionKey{controllerID, actionID}
	b.mu.Lock()
	descriptor, action, err := b.declaration(key)
	b.mu.Unlock()
	if err != nil {
		return nil, err
	}
	// Application options may call other setup APIs. Never run them under our lock.
	configured, err := b.adapter.With(WithMetadata(descriptor, actionID))
	if err != nil {
		return nil, err
	}
	h, err := configured.Handler(fn, options...)
	if err != nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	// Construction does not reserve an ID or hold up compilation; recheck state
	// before publishing in case another setup call bound/finalized it meanwhile.
	if _, _, err = b.declaration(key); err != nil {
		return nil, err
	}
	bound := &BoundAction{controllerID: controllerID, owner: b, action: action, handler: h}
	b.actions[key] = bound
	return bound, nil
}

// declaration is called under mu; application callbacks run only after unlock.
func (b *Bindings) declaration(key actionKey) (*Descriptor, ActionMetadata, error) {
	if err := b.writable(); err != nil {
		return nil, ActionMetadata{}, err
	}
	if b.actions[key] != nil {
		return nil, ActionMetadata{}, invalid("duplicate action binding")
	}
	for _, d := range b.descriptors {
		if d.metadata.ID != key.controller {
			continue
		}
		action, ok := d.Action(key.action)
		if !ok {
			return nil, ActionMetadata{}, invalid("unknown action binding")
		}
		return d, action, nil
	}
	return nil, ActionMetadata{}, invalid("unknown Controller binding")
}

// Handle installs this binding's handler through the native Router/Group.Handle.
// A nil group selects the Router root. A nonnil group must belong to that Router.
// RouteOptions must include a name; the fully prefixed name must be declared for
// this action. Ordinary method/path, middleware and security semantics are native.
// A post-registration mismatch poisons the collection: Router has no removal API,
// so rebuild setup rather than serving that partially configured Router.
func (a *BoundAction) Handle(group *router.Group, method, path string, options ...router.RouteOptions) error {
	if a == nil || a.owner == nil {
		return invalid("uninitialized BoundAction")
	}
	b := a.owner
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.writable(); err != nil {
		return err
	}
	if len(options) != 1 || options[0].Name == "" {
		return invalid("binding requires named RouteOptions")
	}
	opt := options[0]
	opt.Controller = a.controllerID
	if opt.Description == "" {
		opt.Description = a.action.Help
		if opt.Description == "" {
			opt.Description = a.action.Label
		}
	}
	options = []router.RouteOptions{opt}
	before := len(b.router.Routes())
	var err error
	if group == nil {
		err = b.router.Handle(method, path, a.handler, options...)
	} else {
		err = group.Handle(method, path, a.handler, options...)
	}
	if err != nil {
		return err
	}
	after := b.router.Routes()
	if len(after) != before+1 {
		b.failure = invalid("binding group must belong to Router; serialize Router setup")
		return b.failure
	}
	route := after[before]
	if route.Method != method || !slices.Contains(a.action.RouteNames, route.Name) {
		b.failure = fmt.Errorf("%w: route %q is not declared for action %q", ErrConfiguration, route.Name, a.action.ID)
		return b.failure
	}
	a.routes = append(a.routes, route)
	return nil
}

// Finalize validates every declared executable action/route against registrations
// installed by its own BoundAction, then invokes native Router.Finalize. Existing
// routes with matching names alone are insufficient. No handler is returned on
// missing routes/bindings, inconsistent associations or native compilation errors.
// Successful calls return the same native handler and freeze further Bind/Handle.
// Native compilation errors permit retry (for example after configuring a guard).
// Concurrent finalization/configuration returns ErrFinalized while in progress.
func (b *Bindings) Finalize() (http.Handler, error) {
	if b == nil {
		return nil, invalid("nil Bindings")
	}
	b.mu.Lock()
	if b.handler != nil {
		h := b.handler
		b.mu.Unlock()
		return h, nil
	}
	if err := b.writable(); err != nil {
		b.mu.Unlock()
		return nil, err
	}
	if err := b.validate(); err != nil {
		b.mu.Unlock()
		return nil, err
	}
	b.freezing = true
	b.mu.Unlock()
	var h http.Handler
	var err error
	defer func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		// Restore setup state even when application middleware panics at compilation.
		// The panic still propagates; no recovery policy is introduced.
		b.freezing = false
		if err == nil && h != nil {
			b.handler = h
		}
	}()
	h, err = b.router.Finalize()
	return h, err
}

func (b *Bindings) validate() error {
	for _, d := range b.descriptors {
		for _, action := range d.metadata.Actions {
			if len(action.RouteNames) == 0 {
				return invalid("executable action requires declared routes")
			}
			bound := b.actions[actionKey{d.metadata.ID, action.ID}]
			for _, name := range action.RouteNames {
				route, err := b.router.RouteByName(name)
				if err != nil {
					return fmt.Errorf("controller: action %q route: %w", action.ID, err)
				}
				found := false
				if bound != nil {
					for _, registered := range bound.routes {
						if registered.Name == name && registered.Method == route.Method && registered.Pattern == route.Pattern {
							found = true
							break
						}
					}
				}
				if !found {
					return fmt.Errorf("%w: route %q was not installed by action %q", ErrConfiguration, name, action.ID)
				}
			}
		}
	}
	return nil
}

// Binding returns a detached route snapshot only after successful Finalize and
// only for routes installed by this BoundAction. Consumers may advertise these
// bindings as executable metadata; this grants no permission to invoke them.
func (a *BoundAction) Binding(name string) (router.Route, error) {
	if a == nil || a.owner == nil {
		return router.Route{}, invalid("uninitialized BoundAction")
	}
	b := a.owner
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.handler == nil {
		return router.Route{}, invalid("binding is not finalized")
	}
	for _, r := range a.routes {
		if r.Name == name {
			return b.router.RouteByName(name)
		}
	}
	return router.Route{}, invalid("route is not installed by binding")
}

// BindingIdentity is authored identity, independent of route and Go function names.
type BindingIdentity struct{ ControllerID, ActionID string }

// Identity returns immutable authored identity only after successful finalization.
func (a *BoundAction) Identity() (BindingIdentity, error) {
	if a == nil || a.owner == nil {
		return BindingIdentity{}, invalid("uninitialized BoundAction")
	}
	b := a.owner
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.handler == nil {
		return BindingIdentity{}, invalid("binding is not finalized")
	}
	return BindingIdentity{ControllerID: a.controllerID, ActionID: a.action.ID}, nil
}
