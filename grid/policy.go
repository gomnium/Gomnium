package grid

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/rbac"
)

type Operation string

const (
	Read               Operation = "read"
	CreatePermission   Operation = "create"
	UpdatePermission   Operation = "update"
	FilterPermission   Operation = "filter"
	SortPermission     Operation = "sort"
	ExportPermission   Operation = "export"
	OptionsPermission  Operation = "options"
	ActionPermission   Operation = "action"
	InternalPermission Operation = "internal"
	IdentityPermission Operation = "identify"
)

type Access struct {
	GridID        string
	Operation     Operation
	Field, Action string
}

// Policy must use trusted server state. Field="" is the resource check; Field
// requests require independent grants. Callback dependencies require Internal
// independently of Read; they are never automatically serialized.
type Policy interface {
	Allow(context.Context, auth.Principal, Access) (bool, error)
}

// ProtectedPolicy explicitly opts a server policy into protected fields. This
// declaration grants nothing by itself: Allow/AllowMany still decide every
// field operation. Grid also requires a valid Auth principal. PublicPolicy does
// not implement it. Wrappers must deliberately forward this capability.
type ProtectedPolicy interface {
	Policy
	ProtectedFields() bool
}

type PolicyFunc func(context.Context, auth.Principal, Access) (bool, error)

func (f PolicyFunc) Allow(c context.Context, p auth.Principal, a Access) (bool, error) {
	return f(c, p, a)
}

// PublicPolicy is an explicit read-only public grid with a fixed field allowlist.
// No write/action/internal/export permissions are inferred. Rows still need
// source-level public restrictions. Never use it to bypass Auth/RBAC by default.
type PublicPolicy struct{ Fields []string }

func (p PublicPolicy) Allow(_ context.Context, _ auth.Principal, a Access) (bool, error) {
	switch a.Operation {
	case Read, FilterPermission, SortPermission, OptionsPermission:
		return a.Field == "" || slices.Contains(p.Fields, a.Field), nil
	}
	return false, nil
}

// RBACPolicy composes exact application-authored keys through the existing
// Authorizer. Missing resource, field or action mappings deny. Construct once;
// maps are private snapshots and decisions are never cached across requests.
type RBACPolicy struct {
	authorizer *rbac.Authorizer
	resource   string
	fields     map[string]map[Operation]string
	actions    map[string]string
}

func NewRBACPolicy(a *rbac.Authorizer, resource string, fields map[string]map[Operation]string, actions map[string]string) (*RBACPolicy, error) {
	if a == nil || rbac.ValidatePermission(resource) != nil {
		return nil, ErrConfiguration
	}
	p := &RBACPolicy{authorizer: a, resource: resource, fields: map[string]map[Operation]string{}, actions: map[string]string{}}
	for f, ops := range fields {
		if !fieldPattern.MatchString(f) {
			return nil, ErrConfiguration
		}
		p.fields[f] = map[Operation]string{}
		for op, key := range ops {
			if !validOperation(op) || rbac.ValidatePermission(key) != nil {
				return nil, ErrConfiguration
			}
			p.fields[f][op] = key
		}
	}
	for id, key := range actions {
		if !idPattern.MatchString(id) || rbac.ValidatePermission(key) != nil {
			return nil, ErrConfiguration
		}
		p.actions[id] = key
	}
	return p, nil
}
func validOperation(o Operation) bool {
	return slices.Contains([]Operation{Read, CreatePermission, UpdatePermission, FilterPermission, SortPermission, ExportPermission, OptionsPermission, InternalPermission, IdentityPermission}, o)
}

// AllowMany is the optional request-local bulk path. Missing classifications
// become empty, denying checks; field operations retain their read prerequisite.
func (p *RBACPolicy) AllowMany(ctx context.Context, actor auth.Principal, accesses []Access) ([]bool, error) {
	if p == nil || p.authorizer == nil {
		return nil, ErrConfiguration
	}
	checks := make([]rbac.Check, len(accesses))
	for i, a := range accesses {
		checks[i] = rbac.Check{Match: rbac.All, Keys: p.keys(a)}
	}
	decisions, err := p.authorizer.CheckMany(ctx, actor, checks)
	return decisions, policyError(err)
}
func (p *RBACPolicy) keys(a Access) []string {
	keys := []string{p.resource}
	if a.Operation == ActionPermission {
		key := p.actions[a.Action]
		if key == "" {
			return nil
		}
		return append(keys, key)
	}
	if a.Field == "" {
		if a.Operation == Read {
			return keys
		}
		return nil
	}
	grants := p.fields[a.Field]
	key := grants[a.Operation]
	if key == "" {
		return nil
	}
	keys = append(keys, key)
	if slices.Contains([]Operation{FilterPermission, SortPermission, ExportPermission, OptionsPermission}, a.Operation) {
		r := grants[Read]
		if r == "" {
			return nil
		}
		keys = append(keys, r)
	}
	return keys
}
func policyError(err error) error {
	if errors.Is(err, rbac.ErrUnauthenticated) || errors.Is(err, rbac.ErrDenied) {
		return fmt.Errorf("%w: %w", ErrDenied, err)
	}
	return err
}
func (p *RBACPolicy) Allow(ctx context.Context, actor auth.Principal, a Access) (bool, error) {
	if p == nil || p.authorizer == nil {
		return false, ErrConfiguration
	}
	keys := p.keys(a)
	if len(keys) == 0 {
		return false, nil
	}
	ok, err := p.authorizer.CheckAll(ctx, actor, keys...)
	return ok, policyError(err)
}

// ProtectedFields declares support for explicit resource and field grants.
func (*RBACPolicy) ProtectedFields() bool { return true }
