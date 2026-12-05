package grid

import (
	"context"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/orm"
)

// BulkPolicy optionally evaluates all supplied accesses for one principal and
// consistent request snapshot. Output must correspond by index; errors or missing
// results fail closed. Existing Policy implementations retain individual calls.
type BulkPolicy interface {
	AllowMany(context.Context, auth.Principal, []Access) ([]bool, error)
}
type authorizationKey struct{}
type authorizationState struct {
	session   auth.SessionRecord
	decisions map[*Grid]map[Access]bool
}

// Every public operation creates its own scope, even when supplied a context from
// another Grid callback. State cannot be reused by a different principal/request.
func authorizationContext(ctx context.Context, p auth.Principal) context.Context {
	return context.WithValue(ctx, authorizationKey{}, &authorizationState{session: p.Session(), decisions: map[*Grid]map[Access]bool{}})
}
func (g *Grid) accesses() []Access {
	out := []Access{{GridID: g.presentation.ID, Operation: Read}}
	for _, f := range g.fields {
		for _, op := range []Operation{Read, FilterPermission, SortPermission, CreatePermission, UpdatePermission, ExportPermission, OptionsPermission, InternalPermission, IdentityPermission} {
			out = append(out, Access{GridID: g.presentation.ID, Operation: op, Field: f.ID})
		}
	}
	for _, a := range g.actions {
		out = append(out, Access{GridID: g.presentation.ID, Operation: ActionPermission, Action: a.ID})
	}
	return out
}
func (g *Grid) decision(ctx context.Context, p auth.Principal, a Access) (bool, error) {
	bulk, ok := g.policy.(BulkPolicy)
	if !ok {
		return g.policy.Allow(ctx, p, a)
	}
	state, ok := ctx.Value(authorizationKey{}).(*authorizationState)
	if !ok {
		return g.policy.Allow(ctx, p, a)
	}
	if state.session != p.Session() {
		return false, ErrDenied
	}
	decisions, ok := state.decisions[g]
	if !ok {
		accesses := g.accesses()
		values, err := bulk.AllowMany(ctx, p, accesses)
		if err != nil {
			return false, err
		}
		if len(values) != len(accesses) {
			return false, ErrConfiguration
		}
		if err = ctx.Err(); err != nil {
			return false, err
		}
		decisions = make(map[Access]bool, len(accesses))
		for i, key := range accesses {
			decisions[key] = values[i]
		}
		state.decisions[g] = decisions
	}
	return decisions[a], nil
}

// fieldEligible is applied to every authorization path, including the dedicated
// selector bulk plan. Classification cannot be widened by an ordinary policy.
func (g *Grid) fieldEligible(p auth.Principal, id string) bool {
	if id == "" {
		return true
	}
	i, ok := g.byID[id]
	if !ok {
		return false
	}
	switch g.fields[i].Exposure {
	case orm.Public:
		return true
	case orm.Protected:
		policy, ok := g.policy.(ProtectedPolicy)
		return p.Valid() && ok && policy.ProtectedFields()
	default:
		return false
	}
}

// AuthorizeField checks current resource and field grants for a configured field.
// Controllers may reuse this for input DTO authorization before explicit ORM
// writes. It does not bind JSON, authorize a record, or execute a mutation.
// Create/update do not imply read, and respect configured views/read-only fields.
func (g *Grid) AuthorizeField(ctx context.Context, p auth.Principal, field string, op Operation) error {
	return g.authorizeField(authorizationContext(ctx, p), p, field, op)
}

func (g *Grid) authorizeField(ctx context.Context, p auth.Principal, field string, op Operation) error {
	i, ok := g.byID[field]
	if !ok || !validOperation(op) {
		return ErrDenied
	}
	f := g.fields[i]
	allowed, err := g.allow(ctx, p, Read, "", "")
	if err != nil {
		return err
	}
	if !allowed {
		return ErrDenied
	}
	if op == CreatePermission || op == UpdatePermission {
		if alias, ok := g.writeInputs[field]; ok {
			field = alias
		}
		if r := g.relations[field]; r.Assignment != nil && g.writeInputs != nil {
			allowed, err = g.hasSelector(ctx, p, r)
			if err == nil && allowed {
				allowed, err = g.mayAssign(ctx, p, r, op)
			}
			if err != nil {
				return err
			}
			if !allowed {
				return ErrDenied
			}
			return nil
		}
		if !writable(f, op) {
			return ErrDenied
		}
	}
	if op == FilterPermission || op == SortPermission || op == ExportPermission || op == OptionsPermission {
		allowed, err = g.allow(ctx, p, Read, field, "")
		if err != nil {
			return err
		}
		if !allowed {
			return ErrDenied
		}
	}
	allowed, err = g.allow(ctx, p, op, field, "")
	if err != nil {
		return err
	}
	if !allowed {
		return ErrDenied
	}
	return nil
}
