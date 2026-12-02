// Package rbac authorizes trusted Auth principals using additive, exact permission
// grants. Authentication alone grants nothing. Stores must revalidate account and
// identity continuity and read authoritative policy on every call.
package rbac

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gomnium/gomnium/auth"
	"github.com/google/uuid"
)

var (
	ErrConfiguration   = errors.New("rbac: invalid configuration")
	ErrUnauthenticated = errors.New("rbac: authentication required")
	ErrDenied          = errors.New("rbac: access denied")
	ErrInvalid         = errors.New("rbac: invalid input")
	ErrNotFound        = errors.New("rbac: record not found")
	ErrConflict        = errors.New("rbac: conflict")
	ErrCycle           = errors.New("rbac: role inheritance cycle")
	ErrInitialized     = errors.New("rbac: policy already initialized")
	ErrUnavailable     = errors.New("rbac: storage unavailable")
	ErrIntegrity       = errors.New("rbac: invalid policy state")
	ErrLimit           = errors.New("rbac: policy limit exceeded")
)

// Match selects explicit ALL or ANY semantics. Empty requests always deny.
type Match uint8

const (
	All Match = iota
	Any
)

// Store is a trusted concurrent authorization dependency. Check must validate the
// Principal's current enabled account, identity ownership and session continuity,
// then evaluate fresh, consistent policy. It must never authorize raw claims.
// False,nil is ordinary denial; errors are never permission to proceed.
type Store interface {
	Check(context.Context, auth.Principal, Match, []string) (bool, error)
}

// Authorizer holds an explicit store; it owns neither pools nor global state.
type Authorizer struct{ store Store }

func New(store Store) (*Authorizer, error) {
	if auth.Nil(store) {
		return nil, ErrConfiguration
	}
	return &Authorizer{store: store}, nil
}

// Check authorizes a single permission for an Auth-created principal.
func (a *Authorizer) Check(ctx context.Context, p auth.Principal, key string) (bool, error) {
	return a.check(ctx, p, All, []string{key})
}

// CheckAll requires every permission. An empty set denies.
func (a *Authorizer) CheckAll(ctx context.Context, p auth.Principal, keys ...string) (bool, error) {
	return a.check(ctx, p, All, keys)
}

// CheckAny requires at least one permission. An empty set denies.
func (a *Authorizer) CheckAny(ctx context.Context, p auth.Principal, keys ...string) (bool, error) {
	return a.check(ctx, p, Any, keys)
}
func (a *Authorizer) check(ctx context.Context, p auth.Principal, match Match, keys []string) (bool, error) {
	if a == nil || auth.Nil(a.store) {
		return false, ErrConfiguration
	}
	if !ValidPrincipal(p) {
		return false, ErrUnauthenticated
	}
	if err := ValidateRequest(match, keys); err != nil {
		return false, err
	}
	if len(keys) == 0 {
		return false, nil
	}
	allowed, err := a.store.Check(ctx, p, match, append([]string(nil), keys...))
	if err != nil {
		return false, err
	}
	return allowed, nil
}

// ValidPrincipal checks shape, not current authority. Store must revalidate it.
func ValidPrincipal(p auth.Principal) bool {
	return p.Valid() && !p.AuthenticatedAt().After(time.Now()) && p.Identity().Validate() == nil
}

// ValidateRoleKey accepts exact lowercase ASCII keys, 1..64 bytes, starting with
// a letter. It never trims, folds case or expands wildcards.
func ValidateRoleKey(key string) error {
	if !segment(key) {
		return ErrInvalid
	}
	return nil
}
func segment(s string) bool {
	if len(s) < 1 || len(s) > 64 || s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for _, b := range []byte(s) {
		if !(b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '.' || b == '_' || b == '-') {
			return false
		}
	}
	return true
}

// ValidatePermission accepts exactly resource:action, with each component using
// the role-key grammar. Dotted namespaces (employees.salary:read) are distinct
// exact keys; resource/field classification and prerequisite composition belong
// to application services. No normalization, wildcard or action implication exists.
func ValidatePermission(key string) error {
	resource, action, ok := strings.Cut(key, ":")
	if !ok || !segment(resource) || !segment(action) {
		return ErrInvalid
	}
	return nil
}

// ValidateRequest bounds work and rejects malformed keys before storage I/O.
func ValidateRequest(match Match, keys []string) error {
	if match != All && match != Any || len(keys) > 64 {
		return ErrInvalid
	}
	for _, key := range keys {
		if err := ValidatePermission(key); err != nil {
			return err
		}
	}
	return nil
}

// Allows evaluates a validated request against exact authoritative grants.
func Allows(match Match, keys []string, grants []Permission) bool {
	if len(keys) == 0 || ValidateRequest(match, keys) != nil {
		return false
	}
	have := make(map[string]bool, len(grants))
	for _, p := range grants {
		have[p.Key] = true
	}
	for _, key := range keys {
		if match == Any && have[key] {
			return true
		}
		if match == All && !have[key] {
			return false
		}
	}
	return match == All
}

// Role is detached administrative metadata. ParentID is zero-or-one parent;
// permissions flow from parent to descendants, never in the reverse direction.
type Role struct {
	ID                     uuid.UUID
	Key, Name, Description string
	ParentID               *uuid.UUID
	CreatedAt, UpdatedAt   time.Time
}

// Permission is an exact additive grant definition, independent of routes.
type Permission struct {
	ID               uuid.UUID
	Key, Description string
}

// RoleInput supplies stable key and human-readable metadata. Keys are immutable.
type RoleInput struct{ Key, Name, Description string }

func (r RoleInput) Validate() error {
	if ValidateRoleKey(r.Key) != nil || len(r.Name) == 0 || len(r.Name) > 256 || !text(r.Name) || len(r.Description) > 2048 || !text(r.Description) {
		return ErrInvalid
	}
	return nil
}

// ValidateDescription bounds human-readable metadata without normalization.
func ValidateDescription(s string) error {
	if len(s) > 2048 || !text(s) {
		return ErrInvalid
	}
	return nil
}
func text(s string) bool { return utf8.ValidString(s) && !strings.ContainsAny(s, "\x00\r\n") }

// Access is available only through privileged Inspect. AssignedRoles are direct;
// EffectiveRoles additionally contain ancestors. All lists are sorted by key.
type Access struct {
	AssignedRoles, EffectiveRoles []Role
	Permissions                   []Permission
}
