package auth

import (
	"context"
	"errors"
	"net/url"
	"testing"
	"time"
)

type transactionFixture struct {
	t   Transaction
	err error
}

func (t transactionFixture) Put(context.Context, Transaction) error { return t.err }
func (t transactionFixture) Take(context.Context, string, string, string) (Transaction, error) {
	return t.t, t.err
}

type browserFixture struct{}

func (browserFixture) Name() string                        { return "test" }
func (browserFixture) FlowID() string                      { return "test-flow" }
func (browserFixture) AuthorizationURL(Transaction) string { return "https://example.test" }
func (browserFixture) Exchange(context.Context, Transaction, url.Values) (Claims, error) {
	return Claims{}, ErrToken
}
func TestTransactionDefenses(t *testing.T) {
	ctx := context.Background()
	s := &Service{transactions: transactionFixture{t: Transaction{Expires: time.Now().Add(-time.Minute)}}}
	q := url.Values{"state": {Random()}, "code": {"code"}}
	if _, e := s.Complete(ctx, browserFixture{}, Random(), q, Principal{}); !errors.Is(e, ErrExpired) {
		t.Fatal(e)
	}
	s.transactions = transactionFixture{t: Transaction{Expires: time.Now().Add(time.Minute), LinkUser: "other"}}
	p := Principal{user: User{ID: "mine"}, at: time.Now()}
	s.recent = time.Minute
	s.store = userFixture{}
	if _, e := s.Complete(ctx, browserFixture{}, Random(), q, p); !errors.Is(e, ErrState) {
		t.Fatal(e)
	}
	p.at = time.Now().Add(-time.Hour)
	if _, e := s.recentUser(ctx, p); !errors.Is(e, ErrRecent) {
		t.Fatal(e)
	}
}

type userFixture struct{ UserStore }

func (userFixture) Find(context.Context, Key) (User, error) { return User{ID: "mine"}, nil }
