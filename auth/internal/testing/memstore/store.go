// Package memstore is deterministic test/example storage, NOT durable storage.
package memstore

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/gomnium/gomnium/auth"
)

type Store struct {
	mu          sync.Mutex
	users       map[string]auth.User
	identities  map[auth.Key]string
	profiles    map[auth.Key]auth.Profile
	credentials map[string]credential
	linked      map[auth.Key]time.Time
	revoked     map[string]time.Time
	next        int
}
type credential struct{ id, hash string }

func New() *Store {
	return &Store{users: map[string]auth.User{}, identities: map[auth.Key]string{}, profiles: map[auth.Key]auth.Profile{}, credentials: map[string]credential{}, linked: map[auth.Key]time.Time{}, revoked: map[string]time.Time{}}
}
func (s *Store) Add(id, login, hash string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.users[id] = auth.User{ID: id}
	s.credentials[login] = credential{id, hash}
	key := auth.Key{Provider: "local", Issuer: "local", Subject: id}
	s.identities[key] = id
	if _, ok := s.linked[key]; !ok {
		s.linked[key] = time.Now()
	}
}
func (s *Store) Disable(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.users[id]
	u.Disabled = true
	s.users[id] = u
}
func (s *Store) Credential(ctx context.Context, login string) (auth.User, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.credentials[login]
	if !ok {
		return auth.User{}, "", auth.ErrUnknownIdentity
	}
	return s.users[c.id], c.hash, nil
}
func (s *Store) User(ctx context.Context, id string) (auth.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[id]
	if !ok {
		return auth.User{}, auth.ErrUnknownIdentity
	}
	return u, nil
}
func (s *Store) Find(ctx context.Context, k auth.Key) (auth.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.identities[k]
	if !ok {
		return auth.User{}, auth.ErrUnknownIdentity
	}
	return s.users[id], nil
}
func (s *Store) Provision(ctx context.Context, c auth.Claims) (auth.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.identities[c.Key]; ok {
		return auth.User{}, auth.ErrConflict
	}
	if c.Key.Provider == "local" {
		return auth.User{}, auth.ErrProvisioning
	}
	s.next++
	id := fmt.Sprintf("external-%d", s.next)
	u := auth.User{ID: id}
	s.users[id] = u
	s.identities[c.Key] = id
	s.linked[c.Key] = time.Now()
	s.profiles[c.Key] = c.Profile
	return u, nil
}
func (s *Store) Sync(ctx context.Context, id string, c auth.Claims, _ time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.identities[c.Key] != id {
		return auth.ErrConflict
	}
	if s.users[id].Disabled {
		return auth.ErrDisabled
	}
	c.Profile.Groups = append([]string(nil), c.Profile.Groups...)
	s.profiles[c.Key] = c.Profile
	return nil
}
func (s *Store) Link(ctx context.Context, actor auth.SessionRecord, c auth.Claims, _ time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.validateLocked(actor); err != nil {
		return err
	}
	id := actor.UserID
	if _, exists := s.identities[c.Key]; exists {
		return auth.ErrConflict
	}
	if c.Key.Provider == "local" && c.Key.Subject != id {
		return auth.ErrConflict
	}
	s.identities[c.Key] = id
	s.linked[c.Key] = time.Now()
	c.Profile.Groups = append([]string(nil), c.Profile.Groups...)
	s.profiles[c.Key] = c.Profile
	return nil
}
func (s *Store) Unlink(ctx context.Context, actor auth.SessionRecord, k auth.Key) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.validateLocked(actor); err != nil {
		return err
	}
	id := actor.UserID
	if s.identities[k] != id {
		return auth.ErrConflict
	}
	count := 0
	for _, owner := range s.identities {
		if owner == id {
			count++
		}
	}
	if count < 2 {
		return auth.ErrLastMethod
	}
	delete(s.identities, k)
	delete(s.linked, k)
	delete(s.profiles, k)
	if k.Provider == "local" {
		for login, c := range s.credentials {
			if c.id == id {
				delete(s.credentials, login)
			}
		}
	}
	return nil
}
func (s *Store) Profile(k auth.Key) auth.Profile {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.profiles[k]
	p.Groups = append([]string(nil), p.Groups...)
	return p
}

// ValidateSession enforces identity continuity and a test-only account barrier.
func (s *Store) ValidateSession(ctx context.Context, actor auth.SessionRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.validateLocked(actor)
}
func (s *Store) validateLocked(actor auth.SessionRecord) error {
	user, ok := s.users[actor.UserID]
	if !ok || actor.UserID == "" || s.identities[actor.Key] != actor.UserID {
		return auth.ErrCredentials
	}
	if user.Disabled {
		return auth.ErrDisabled
	}
	if actor.AuthenticatedAt.IsZero() || actor.AuthenticatedAt.After(time.Now()) || actor.AuthenticatedAt.Before(s.linked[actor.Key]) || actor.AuthenticatedAt.Before(s.revoked[actor.UserID]) {
		return auth.ErrCredentials
	}
	return nil
}

// Revoke is a single-process example of advancing application session policy.
// Distributed applications need authoritative transactional clocks/versions.
func (s *Store) Revoke(id string) { s.mu.Lock(); defer s.mu.Unlock(); s.revoked[id] = time.Now() }
