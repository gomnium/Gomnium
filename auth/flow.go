package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"net/url"
	"sync"
	"time"
)

var errBrowserTransactions = fmt.Errorf("%w: browser operations require Transactions", ErrConfiguration)

// Random returns 256 bits from the system CSPRNG, encoded without padding.
func Random() string {
	var b [32]byte
	_, err := rand.Read(b[:])
	if err != nil {
		panic("auth: system random source failed")
	}
	return base64.RawURLEncoding.EncodeToString(b[:])
}

// Begin starts login. Binding must come from trusted server-side browser state.
func (s *Service) Begin(ctx context.Context, p BrowserProvider, binding string) (string, error) {
	return s.begin(ctx, p, binding, SessionRecord{})
}
func (s *Service) BeginLink(ctx context.Context, p BrowserProvider, binding string, current Principal) (string, error) {
	if Nil(s.transactions) {
		return "", errBrowserTransactions
	}
	_, err := s.recentUser(ctx, current)
	if err != nil {
		return "", err
	}
	return s.begin(ctx, p, binding, current.Session())
}
func (s *Service) begin(ctx context.Context, p BrowserProvider, binding string, actor SessionRecord) (string, error) {
	if Nil(s.transactions) {
		return "", errBrowserTransactions
	}
	if Nil(p) || p.FlowID() == "" {
		return "", ErrInvalidProvider
	}
	if len(binding) < 32 || len(binding) > 256 {
		return "", ErrState
	}
	tx := Transaction{State: Random(), Verifier: Random(), Nonce: Random(), Binding: binding, Expires: time.Now().Add(5 * time.Minute), Provider: p.FlowID(), LinkUser: actor.UserID, LinkSession: actor}
	if err := s.transactions.Put(ctx, tx); err != nil {
		return "", safe(err)
	}
	return p.AuthorizationURL(tx), nil
}

// Complete atomically consumes a callback. For linking, current must be resumed
// from the SAME trusted browser session. It never accepts a target ID from HTTP.
// Returns the existing principal on a successful link, without changing login.
func (s *Service) Complete(ctx context.Context, p BrowserProvider, binding string, q url.Values, current Principal) (Principal, error) {
	if Nil(s.transactions) {
		return Principal{}, errBrowserTransactions
	}
	if Nil(p) {
		return Principal{}, ErrInvalidProvider
	}
	if len(q["state"]) != 1 || len(q.Get("state")) != 43 {
		return Principal{}, ErrState
	}
	tx, err := s.transactions.Take(ctx, q.Get("state"), binding, p.FlowID())
	if err != nil {
		s.event(ctx, "callback_rejected", p.Name())
		return Principal{}, safe(err)
	}
	if !time.Now().Before(tx.Expires) {
		return Principal{}, ErrExpired
	}
	if tx.LinkUser != "" {
		u, e := s.recentUser(ctx, current)
		if e != nil {
			return Principal{}, e
		}
		actor := current.Session()
		if u.ID != tx.LinkUser || actor.UserID != tx.LinkSession.UserID || actor.Key != tx.LinkSession.Key || !actor.AuthenticatedAt.Equal(tx.LinkSession.AuthenticatedAt) {
			return Principal{}, ErrState
		}
	}
	if len(q["code"]) != 1 || q.Get("code") == "" || len(q.Get("code")) > 4096 || len(q["error"]) != 0 {
		return Principal{}, ErrToken
	}
	c, err := p.Exchange(ctx, tx, q)
	if err != nil {
		s.event(ctx, "callback_rejected", p.Name())
		return Principal{}, safe(err)
	}
	if c.Key.Provider != p.Name() {
		return Principal{}, ErrToken
	}
	if tx.LinkUser != "" {
		if err = s.link(ctx, current, p.Name(), c); err != nil {
			return Principal{}, err
		}
		return current, nil
	}
	return s.resolve(ctx, c)
}

// MemoryTransactions is bounded, expiration-aware process-local transaction
// storage. It starts no goroutine. Multi-instance apps must supply shared storage
// with atomic compare-and-delete semantics; sticky sessions alone lack durability.
type MemoryTransactions struct {
	mu       sync.Mutex
	capacity int
	items    map[string]Transaction
}

func NewMemoryTransactions(capacity int) (*MemoryTransactions, error) {
	if capacity < 1 || capacity > 100000 {
		return nil, ErrConfiguration
	}
	return &MemoryTransactions{capacity: capacity, items: map[string]Transaction{}}, nil
}
func (m *MemoryTransactions) Put(ctx context.Context, t Transaction) error {
	if err := ctx.Err(); err != nil {
		return ErrUnavailable
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	for k, v := range m.items {
		if !now.Before(v.Expires) {
			delete(m.items, k)
		}
	}
	if len(m.items) >= m.capacity {
		return ErrUnavailable
	}
	if t.State == "" || t.Binding == "" || t.Provider == "" || !now.Before(t.Expires) || t.Expires.After(now.Add(5*time.Minute)) {
		return ErrState
	}
	if _, ok := m.items[t.State]; ok {
		return ErrConflict
	}
	m.items[t.State] = t
	return nil
}
func (m *MemoryTransactions) Take(ctx context.Context, state, binding, provider string) (Transaction, error) {
	if ctx.Err() != nil {
		return Transaction{}, ErrUnavailable
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.items[state]
	if !ok || subtle.ConstantTimeCompare([]byte(t.Binding), []byte(binding)) != 1 || t.Provider != provider {
		return Transaction{}, ErrState
	}
	delete(m.items, state)
	if !time.Now().Before(t.Expires) {
		return Transaction{}, ErrExpired
	}
	return t, nil
}
