// Package auth coordinates verified provider identities and application accounts.
// Providers and stores are trusted application dependencies; no HTTP claim or
// client-supplied user ID is accepted as authentication evidence.
package auth

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

// ProvisionPolicy is explicit opt-in. nil denies creation; invitation/application
// approval policies must atomically consume approval in UserStore.Provision.
type ProvisionPolicy func(context.Context, Claims) error

// AutomaticProvisioning explicitly permits new accounts; never merges by email.
func AutomaticProvisioning(context.Context, Claims) error { return nil }

// Options configures orchestration; creation is denied unless Provision permits it.
type Options struct {
	Store        UserStore
	Transactions Transactions // Optional for credentials; required by Begin/BeginLink/Complete.
	Provision    ProvisionPolicy
	Logger       *slog.Logger
	RecentAge    time.Duration
}

// Service coordinates trusted providers and application accounts. Construct with
// NewService and share concurrently; dependencies must be safe for concurrent use.
type Service struct {
	store        UserStore
	transactions Transactions
	provision    ProvisionPolicy
	log          *slog.Logger
	recent       time.Duration
}

// NewService validates explicit dependencies without starting workers or I/O.
func NewService(o Options) (*Service, error) {
	if Nil(o.Store) || o.RecentAge < 0 || o.RecentAge > 15*time.Minute {
		return nil, ErrConfiguration
	}
	if o.RecentAge == 0 {
		o.RecentAge = 5 * time.Minute
	}
	return &Service{o.Store, o.Transactions, o.Provision, o.Logger, o.RecentAge}, nil
}
func (s *Service) event(ctx context.Context, code, provider string) {
	if s.log != nil {
		s.log.InfoContext(ctx, "authentication event", "reason", code, "provider", provider)
	}
}
func (s *Service) resolve(ctx context.Context, c Claims) (Principal, error) {
	if err := c.Validate(); err != nil {
		return Principal{}, err
	}
	c = copyClaims(c)
	u, err := s.store.Find(ctx, c.Key)
	if errors.Is(err, ErrUnknownIdentity) {
		if s.provision == nil {
			return Principal{}, ErrProvisioning
		}
		if err = s.provision(ctx, copyClaims(c)); err != nil {
			return Principal{}, ErrProvisioning
		}
		u, err = s.store.Provision(ctx, c)
		created := err == nil
		if errors.Is(err, ErrConflict) {
			u, err = s.store.Find(ctx, c.Key)
		}
		if created {
			s.event(ctx, "account_provisioned", c.Key.Provider)
		}
	}
	if err != nil {
		return Principal{}, safe(err)
	}
	if u.ID == "" {
		return Principal{}, ErrInternal
	}
	if u.Disabled {
		return Principal{}, ErrDisabled
	}
	now := time.Now()
	if err = s.store.Sync(ctx, u.ID, c, now); err != nil {
		return Principal{}, safe(err)
	}
	s.event(ctx, "authentication_success", c.Key.Provider)
	return Principal{u, c, now}, nil
}

// Authenticate verifies credentials, resolves an enabled account and syncs metadata.
func (s *Service) Authenticate(ctx context.Context, p CredentialProvider, c Credentials) (Principal, error) {
	if Nil(p) {
		return Principal{}, ErrInvalidProvider
	}
	v, err := p.Verify(ctx, c)
	if err != nil {
		code := "authentication_failed"
		if errors.Is(err, ErrUnavailable) {
			code = "provider_unavailable"
		}
		s.event(ctx, code, p.Name())
		return Principal{}, safe(err)
	}
	if v.Key.Provider != p.Name() {
		return Principal{}, ErrToken
	}
	result, err := s.resolve(ctx, v)
	if err != nil {
		s.event(ctx, "authentication_failed", p.Name())
	}
	return result, err
}

// Resume rechecks current ownership and disabled status on EVERY request.
func (s *Service) Resume(ctx context.Context, r SessionRecord) (Principal, error) {
	if r.UserID == "" || r.AuthenticatedAt.IsZero() || r.AuthenticatedAt.After(time.Now()) {
		return Principal{}, ErrCredentials
	}
	u, err := s.store.Find(ctx, r.Key)
	if err != nil {
		return Principal{}, safe(err)
	}
	if u.ID != r.UserID {
		return Principal{}, ErrCredentials
	}
	if u.Disabled {
		return Principal{}, ErrDisabled
	}
	if validator, ok := s.store.(SessionValidator); ok {
		if err := validator.ValidateSession(ctx, r); err != nil {
			return Principal{}, safe(err)
		}
	}
	return Principal{user: u, claims: Claims{Key: r.Key}, at: r.AuthenticatedAt}, nil
}
func (s *Service) recentUser(ctx context.Context, p Principal) (User, error) {
	if !p.Valid() || time.Since(p.at) < 0 || time.Since(p.at) > s.recent {
		return User{}, ErrRecent
	}
	current, err := s.Resume(ctx, p.Session())
	if err != nil {
		return User{}, err
	}
	return current.User(), nil
}

// Unlink removes an owned identity after recent authentication and store checks.
func (s *Service) Unlink(ctx context.Context, p Principal, key Key) error {
	_, err := s.recentUser(ctx, p)
	if err != nil {
		return err
	}
	if err = s.store.Unlink(ctx, p.Session(), key); err != nil {
		return safe(err)
	}
	s.event(ctx, "identity_unlinked", key.Provider)
	return nil
}

// LinkCredentials verifies a new credential method; target comes from Principal.
func (s *Service) LinkCredentials(ctx context.Context, p Principal, provider CredentialProvider, c Credentials) error {
	_, err := s.recentUser(ctx, p)
	if err != nil {
		return err
	}
	if Nil(provider) {
		return ErrInvalidProvider
	}
	v, err := provider.Verify(ctx, c)
	if err != nil {
		return safe(err)
	}
	return s.link(ctx, p, provider.Name(), v)
}
func (s *Service) link(ctx context.Context, actor Principal, name string, c Claims) error {
	// Verification may have performed slow I/O; recheck recency and revocation.
	user, err := s.recentUser(ctx, actor)
	if err != nil {
		return err
	}
	id := user.ID
	if c.Key.Provider != name {
		return ErrToken
	}
	if err := c.Validate(); err != nil {
		return err
	}
	if c.Key.Provider == "local" && c.Key.Subject != id {
		return ErrConflict
	}
	if err := s.store.Link(ctx, actor.Session(), copyClaims(c), time.Now()); err != nil {
		return safe(err)
	}
	s.event(ctx, "identity_linked", name)
	return nil
}
