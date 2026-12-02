package auth

import (
	"context"
	"time"
)

// UserStore is trusted application persistence. All operations are concurrency-safe.
// Sync may map its exact authentication timestamp to store-owned revisions; callers
// must not manufacture a trusted SessionRecord without a successful matching Sync.
// Provision enforces unique identity triples. Sync checks current enabled ownership.
// Link/Unlink receive the authenticating actor, never merely a target user ID.
// In the SAME transaction as the mutation, they must check actor.Key still belongs
// to actor.UserID, the account is enabled, and no unlink/revocation/reassignment
// since actor.AuthenticatedAt invalidated that authentication. Unlink additionally
// checks target ownership and preserves a usable method or verified recovery.
// Serialize these checks against concurrent link/unlink/revocation, including ABA
// (unlink then relink of the same key). Use database locks/versions/constraints,
// not a process mutex in multi-instance applications. Return ErrCredentials for
// invalidated actors, ErrDisabled for disabled accounts, ErrConflict for targets.
type UserStore interface {
	User(context.Context, string) (User, error)
	Find(context.Context, Key) (User, error)
	Provision(context.Context, Claims) (User, error)
	Sync(context.Context, string, Claims, time.Time) error
	Link(context.Context, SessionRecord, Claims, time.Time) error
	Unlink(context.Context, SessionRecord, Key) error
}

// CredentialStore resolves identifiers according to explicit application policy.
// Unknown identifiers return ErrUnknownIdentity. Hashes never leave this boundary
// except to the local verifier. Password updates belong to the application.
type CredentialStore interface {
	Credential(context.Context, string) (User, string, error)
}

// VersionedCredentialStore optionally binds successful local verification to a
// store-owned opaque revision. Local prefers this capability when present and
// passes the revision to UserStore.Sync in Claims.CredentialVersion. Sync must
// atomically reject a replaced/revoked credential. Password changes advance the
// revision; a compare-and-swap hash upgrade may retain it. Wrappers must forward
// this capability when their underlying store relies on it.
type VersionedCredentialStore interface {
	VersionedCredential(context.Context, string) (User, string, string, error)
}

// Transactions must bound capacity and TTL and atomically consume once, checking
// binding AND provider before returning secrets. Shared replicas need shared storage.
type Transactions interface {
	Put(context.Context, Transaction) error
	Take(context.Context, string, string, string) (Transaction, error)
}

// SessionValidator is an optional UserStore capability invoked by Resume and
// sensitive-operation prechecks after enabled identity ownership is verified.
// Use authoritative store-backed not-before/revocation policy to reject stale
// sessions (including unlink/relink ABA). Errors fail closed and are sanitized.
// It cannot cancel already-authorized handlers or close a read/write race: the
// mandatory atomic Link/Unlink actor checks remain necessary. Timestamp policies
// need an authoritative clock/order; stores may map records to their own versions.
// Applications must advance policy on logout/password changes when required;
// SCS Logout alone does not manage this policy or promise strict revocation.
type SessionValidator interface {
	ValidateSession(context.Context, SessionRecord) error
}
