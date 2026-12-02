package rbac

import (
	"context"
	"slices"

	"github.com/gomnium/gomnium/auth"
)

// Check is one exact ALL/ANY permission request. Empty Keys always denies.
type Check struct {
	Match Match
	Keys  []string
}

const (
	MaxChecks    = 4096
	MaxCheckKeys = 16384
)

// BulkStore evaluates the complete batch after one server-side principal and
// policy read. Implementations must preserve Store continuity/revocation checks
// and evaluate a consistent snapshot. Results correspond to checks by index.
// Errors return no usable decisions. No snapshot may outlive this call.
type BulkStore interface {
	CheckMany(context.Context, auth.Principal, []Check) ([]bool, error)
}

func ValidateChecks(checks []Check) error {
	if len(checks) > MaxChecks {
		return ErrInvalid
	}
	total := 0
	for _, c := range checks {
		total += len(c.Keys)
		if total > MaxCheckKeys {
			return ErrInvalid
		}
		if err := ValidateRequest(c.Match, c.Keys); err != nil {
			return err
		}
	}
	return nil
}

// CheckMany validates the complete request before I/O. BulkStore implementations
// resolve current grants once. Existing stores retain the safe individual-check
// fallback (which does not promise a single policy snapshot). Nothing is cached.
func (a *Authorizer) CheckMany(ctx context.Context, p auth.Principal, checks []Check) ([]bool, error) {
	if a == nil || auth.Nil(a.store) {
		return nil, ErrConfiguration
	}
	if !ValidPrincipal(p) {
		return nil, ErrUnauthenticated
	}
	if err := ValidateChecks(checks); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	owned := slices.Clone(checks)
	for i := range owned {
		owned[i].Keys = slices.Clone(owned[i].Keys)
	}
	decisions := make([]bool, len(owned))
	var err error
	if len(owned) == 0 {
		return decisions, nil
	}
	if store, ok := a.store.(BulkStore); ok {
		decisions, err = store.CheckMany(ctx, p, owned)
		if err != nil {
			return nil, err
		}
		if len(decisions) != len(owned) {
			return nil, ErrIntegrity
		}
	} else {
		for i, c := range owned {
			if err = ctx.Err(); err != nil {
				return nil, err
			}
			if len(c.Keys) == 0 {
				continue
			}
			decisions[i], err = a.store.Check(ctx, p, c.Match, c.Keys)
			if err != nil {
				return nil, err
			}
		}
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	// Empty requests deny even if a faulty bulk implementation returned true.
	for i, c := range checks {
		if len(c.Keys) == 0 {
			decisions[i] = false
		}
	}
	return slices.Clone(decisions), nil
}

// Decide evaluates a validated batch against one effective grant union in O(keys
// + grants). It owns no authentication, cache or store; stores must first validate
// the principal and obtain consistent authoritative grants.
func Decide(checks []Check, grants []Permission) ([]bool, error) {
	if err := ValidateChecks(checks); err != nil {
		return nil, err
	}
	have := make(map[string]bool, len(grants))
	for _, g := range grants {
		if ValidatePermission(g.Key) != nil {
			return nil, ErrIntegrity
		}
		have[g.Key] = true
	}
	out := make([]bool, len(checks))
	for i, c := range checks {
		if len(c.Keys) == 0 {
			continue
		}
		out[i] = c.Match == All
		for _, key := range c.Keys {
			if c.Match == All && !have[key] {
				out[i] = false
				break
			}
			if c.Match == Any && have[key] {
				out[i] = true
				break
			}
		}
	}
	return out, nil
}
