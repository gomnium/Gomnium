// Package local verifies application-owned Argon2id password credentials.
package local

import (
	"context"
	"errors"

	"github.com/alexedwards/argon2id"
	"github.com/gomnium/gomnium/auth"
)

// Name is the canonical Registry mechanism namespace.
const Name = "local"

// Options are copied. Zero Params use 64 MiB, 3 iterations, 1 lane, 16-byte
// salt and 32-byte key. ConcurrentWork defaults to 2, maximum 16. Work is bounded
// per instance; reuse instances and impose application/global admission limits.
type Options struct {
	Store          auth.CredentialStore
	Params         *argon2id.Params
	ConcurrentWork int
}

// Provider is a bounded Argon2id credential verifier.
// Construct with New; methods may be called concurrently.
type Provider struct {
	store  auth.CredentialStore
	params argon2id.Params
	slots  chan struct{}
	dummy  string
}

func init() { auth.MustRegister(Name, func(o Options) (auth.Provider, error) { return New(o) }, nil) }
func valid(p *argon2id.Params) bool {
	return p.Memory >= 19*1024 && p.Memory <= 256*1024 && p.Iterations >= 2 && p.Iterations <= 6 && p.Parallelism >= 1 && p.Parallelism <= 4 && p.SaltLength >= 16 && p.SaltLength <= 64 && p.KeyLength >= 16 && p.KeyLength <= 64
}

// New validates and copies provider configuration; imports never construct it.
func New(o Options) (*Provider, error) {
	if auth.Nil(o.Store) {
		return nil, auth.ErrConfiguration
	}
	p := argon2id.Params{Memory: 64 * 1024, Iterations: 3, Parallelism: 1, SaltLength: 16, KeyLength: 32}
	if o.Params != nil {
		p = *o.Params
	}
	if !valid(&p) || o.ConcurrentWork < 0 || o.ConcurrentWork > 16 {
		return nil, auth.ErrConfiguration
	}
	if o.ConcurrentWork == 0 {
		o.ConcurrentWork = 2
	}
	v := &Provider{store: o.Store, params: p, slots: make(chan struct{}, o.ConcurrentWork)}
	var err error
	v.dummy, err = argon2id.CreateHash(auth.Random(), &p)
	if err != nil {
		return nil, auth.ErrInternal
	}
	return v, nil
}
func (*Provider) Name() string { return Name }
func (p *Provider) enter(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return auth.ErrUnavailable
	default:
	}
	select {
	case p.slots <- struct{}{}:
		return nil
	default:
		return auth.ErrUnavailable
	}
}

// Hash never persists the password/hash. A password is 15..1024 bytes; no silent
// truncation, trimming, composition rules or identifier normalization is applied.
func (p *Provider) Hash(ctx context.Context, password string) (string, error) {
	if len(password) < 15 || len(password) > 1024 {
		return "", auth.ErrCredentials
	}
	if err := p.enter(ctx); err != nil {
		return "", err
	}
	defer func() { <-p.slots }()
	v, err := argon2id.CreateHash(password, &p.params)
	if err != nil {
		return "", auth.ErrInternal
	}
	return v, nil
}

// NeedsRehash rejects corrupt/resource-excessive PHC hashes before expensive work.
// It never allocates Argon2 memory while inspecting a stored hash.
func (p *Provider) NeedsRehash(hash string) (bool, error) {
	if len(hash) > 512 {
		return false, auth.ErrCredentials
	}
	v, _, _, err := argon2id.DecodeHash(hash)
	if err != nil || !valid(v) {
		return false, auth.ErrCredentials
	}
	return *v != p.params, nil
}
func (p *Provider) Verify(ctx context.Context, c auth.Credentials) (auth.Claims, error) {
	if c.Identifier == "" || len(c.Identifier) > 512 || c.Password == "" || len(c.Password) > 1024 {
		return auth.Claims{}, auth.ErrCredentials
	}
	if err := p.enter(ctx); err != nil {
		return auth.Claims{}, err
	}
	defer func() { <-p.slots }()
	var u auth.User
	var hash, revision string
	var err error
	if versioned, ok := p.store.(auth.VersionedCredentialStore); ok {
		u, hash, revision, err = versioned.VersionedCredential(ctx, c.Identifier)
	} else {
		u, hash, err = p.store.Credential(ctx, c.Identifier)
	}
	unknown := errors.Is(err, auth.ErrUnknownIdentity)
	if err != nil && !unknown {
		return auth.Claims{}, auth.ErrUnavailable
	}
	if unknown {
		hash = p.dummy
	}
	rehash, e := p.NeedsRehash(hash)
	if e != nil {
		_, _ = argon2id.ComparePasswordAndHash(c.Password, p.dummy)
		return auth.Claims{}, auth.ErrCredentials
	}
	ok, e := argon2id.ComparePasswordAndHash(c.Password, hash)
	if e != nil || !ok || unknown || u.Disabled || u.ID == "" {
		return auth.Claims{}, auth.ErrCredentials
	}
	v := auth.Claims{Key: auth.Key{Provider: Name, Issuer: "local", Subject: u.ID}, Rehash: rehash, CredentialVersion: revision}
	if err = v.Validate(); err != nil {
		return auth.Claims{}, auth.ErrCredentials
	}
	return v, nil
}
