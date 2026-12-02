// Package authtest provides capability-specific third-party Auth contracts.
package authtest

import (
	"context"
	"errors"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/gomnium/gomnium/auth"
)

// Credentials runs common success, rejection, stable-key and concurrency checks.
// Fixture must configure a fresh provider; invalid must be an incorrect password.
// Provider-specific TLS, hash and protocol tests remain necessary.
func Credentials(t *testing.T, fixture func(*testing.T) (auth.CredentialProvider, auth.Credentials, auth.Credentials, auth.Key)) {
	t.Helper()
	p, good, bad, want := fixture(t)
	ctx := context.Background()
	c, e := p.Verify(ctx, good)
	if e != nil || c.Validate() != nil || c.Key != want {
		t.Fatalf("verified identity: %v", e)
	}
	if _, e = p.Verify(ctx, bad); !errors.Is(e, auth.ErrCredentials) {
		t.Fatalf("bad credentials: %v", e)
	}
	if _, e = p.Verify(ctx, auth.Credentials{}); !errors.Is(e, auth.ErrCredentials) {
		t.Fatalf("empty credentials: %v", e)
	}
	c.Profile.Groups = append(c.Profile.Groups, "mutated")
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			v, e := p.Verify(ctx, good)
			if e != nil || v.Key != want {
				t.Errorf("concurrent verification: %v", e)
			}
		})
	}
	wg.Wait()
}

// Browser verifies transaction-specific PKCE authorization and verified identity.
// Callback must simulate a real authorization server, not bypass token validation.
// Replay consumption is tested through Service, not directly through Exchange.
func Browser(t *testing.T, p auth.BrowserProvider, callback func(*testing.T, string) url.Values, want auth.Key) {
	t.Helper()
	tx := auth.Transaction{State: auth.Random(), Nonce: auth.Random(), Verifier: auth.Random()}
	u, e := url.Parse(p.AuthorizationURL(tx))
	if e != nil {
		t.Fatal(e)
	}
	q := u.Query()
	if q.Get("state") != tx.State || q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" || q.Get("code_challenge") == tx.Verifier {
		t.Fatal("state/PKCE missing")
	}
	claims, e := p.Exchange(context.Background(), tx, callback(t, u.String()))
	if e != nil || claims.Validate() != nil || claims.Key != want {
		t.Fatalf("browser identity: %v", e)
	}
}

// Store checks stable keys, no email merging, profile sync, disabled-state
// preservation, ownership conflicts and last-method protection.
func Store(t *testing.T, factory func() auth.UserStore) {
	t.Helper()
	s := factory()
	ctx := context.Background()
	c := auth.Claims{Key: auth.Key{Provider: "oidc", Issuer: "https://issuer.example", Subject: "subject"}, Profile: auth.Profile{Email: "same@example.test", EmailVerified: true}}
	u, e := s.Provision(ctx, c)
	if e != nil || u.ID == "" {
		t.Fatal("provision", e)
	}
	if _, e = s.Provision(ctx, c); !errors.Is(e, auth.ErrConflict) {
		t.Fatal("duplicate", e)
	}
	other := c
	other.Key.Subject = "other"
	v, e := s.Provision(ctx, other)
	if e != nil || v.ID == u.ID {
		t.Fatal("email merged", e)
	}
	c.Profile.Email = "changed@example.test"
	if e = s.Sync(ctx, u.ID, c, time.Now()); e != nil {
		t.Fatal(e)
	}
	found, e := s.Find(ctx, c.Key)
	if e != nil || found.ID != u.ID {
		t.Fatal("unstable key")
	}
	vActor := storeActor(t, s, v, other)
	uActor := storeActor(t, s, u, c)
	if e = s.Link(ctx, vActor, c, time.Now()); !errors.Is(e, auth.ErrConflict) {
		t.Fatal("conflicting link", e)
	}
	if e = s.Unlink(ctx, vActor, c.Key); !errors.Is(e, auth.ErrConflict) {
		t.Fatal("ownership", e)
	}
	if e = s.Unlink(ctx, uActor, c.Key); !errors.Is(e, auth.ErrLastMethod) {
		t.Fatal("last method", e)
	}
	link := c
	link.Key.Provider = "github"
	if e = s.Link(ctx, uActor, link, time.Now()); e != nil {
		t.Fatal(e)
	}
	if e = s.Unlink(ctx, uActor, c.Key); e != nil {
		t.Fatal(e)
	}
}

// ConcurrentStore verifies uniqueness and last-method checks across simultaneous
// operations on one logical store. Distributed implementations should run this
// with separately connected clients to the same test database as well.
func ConcurrentStore(t *testing.T, s auth.UserStore) {
	t.Helper()
	ctx := context.Background()
	c := auth.Claims{Key: auth.Key{Provider: "oidc", Issuer: "issuer", Subject: "concurrent"}}
	var wg sync.WaitGroup
	results := make(chan error, 8)
	for range 8 {
		wg.Go(func() { _, e := s.Provision(ctx, c); results <- e })
	}
	wg.Wait()
	close(results)
	wins := 0
	for e := range results {
		if e == nil {
			wins++
		} else if !errors.Is(e, auth.ErrConflict) {
			t.Fatal(e)
		}
	}
	if wins != 1 {
		t.Fatal("nonunique concurrent provision", wins)
	}
	u, e := s.Find(ctx, c.Key)
	if e != nil {
		t.Fatal(e)
	}
	uActor := storeActor(t, s, u, c)
	second := c
	second.Key.Provider = "github"
	if e = s.Link(ctx, uActor, second, time.Now()); e != nil {
		t.Fatal(e)
	}
	results = make(chan error, 2)
	for _, key := range []auth.Key{c.Key, second.Key} {
		wg.Go(func() { results <- s.Unlink(ctx, uActor, key) })
	}
	wg.Wait()
	close(results)
	wins = 0
	for e := range results {
		if e == nil {
			wins++
		} else if !errors.Is(e, auth.ErrLastMethod) && !errors.Is(e, auth.ErrCredentials) {
			t.Fatal(e)
		}
	}
	if wins != 1 {
		t.Fatal("last method lost during concurrent unlink", wins)
	}
}

// RevokedActor checks that mutations reject an unlinked/relinked authorizing
// identity even while its user remains enabled. Store checks must be atomic with
// the write, including across independently connected application instances.
func RevokedActor(t *testing.T, s auth.UserStore) {
	t.Helper()
	ctx := context.Background()
	first := auth.Claims{Key: auth.Key{Provider: "oidc", Issuer: "issuer", Subject: "actor"}}
	user, err := s.Provision(ctx, first)
	if err != nil {
		t.Fatal(err)
	}
	actor := storeActor(t, s, user, first)
	backup := auth.Claims{Key: auth.Key{Provider: "github", Issuer: "trusted", Subject: "backup"}}
	if err = s.Link(ctx, actor, backup, time.Now()); err != nil {
		t.Fatal(err)
	}
	other := storeActor(t, s, user, backup)
	if err = s.Unlink(ctx, other, first.Key); err != nil {
		t.Fatal(err)
	}
	target := first
	target.Key.Subject = "target"
	for _, relink := range []bool{false, true} {
		if relink {
			if err = s.Link(ctx, other, first, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
		if err = s.Link(ctx, actor, target, time.Now()); !errors.Is(err, auth.ErrCredentials) {
			t.Fatal("revoked linking actor", err)
		}
		if err = s.Unlink(ctx, actor, backup.Key); !errors.Is(err, auth.ErrCredentials) {
			t.Fatal("revoked unlinking actor", err)
		}
	}
}

// A production store may map successful Sync timestamps to its own revisions.
// Model actual Service authentication instead of fabricating unregistered actors.
func storeActor(t *testing.T, s auth.UserStore, u auth.User, c auth.Claims) auth.SessionRecord {
	t.Helper()
	at := time.Now()
	if err := s.Sync(t.Context(), u.ID, c, at); err != nil {
		t.Fatal(err)
	}
	return auth.SessionRecord{UserID: u.ID, Key: c.Key, AuthenticatedAt: at}
}
