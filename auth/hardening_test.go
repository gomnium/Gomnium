package auth_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/authtest"
	"github.com/gomnium/gomnium/auth/internal/testing/memstore"
)

type mutationStore struct {
	*memstore.Store
	beforeLink, beforeUnlink func()
}

func (s *mutationStore) Link(ctx context.Context, actor auth.SessionRecord, c auth.Claims, at time.Time) error {
	if s.beforeLink != nil {
		s.beforeLink()
	}
	return s.Store.Link(ctx, actor, c, at)
}
func (s *mutationStore) Unlink(ctx context.Context, actor auth.SessionRecord, key auth.Key) error {
	if s.beforeUnlink != nil {
		s.beforeUnlink()
	}
	return s.Store.Unlink(ctx, actor, key)
}

type hookedProvider struct {
	*provider
	exchange, verify func()
}

func (p hookedProvider) Exchange(ctx context.Context, tx auth.Transaction, q url.Values) (auth.Claims, error) {
	if p.exchange != nil {
		p.exchange()
	}
	return p.provider.Exchange(ctx, tx, q)
}
func (p hookedProvider) Verify(ctx context.Context, c auth.Credentials) (auth.Claims, error) {
	if p.verify != nil {
		p.verify()
	}
	return p.provider.Verify(ctx, c)
}

// Two login methods on the same account; both principals come from real Service
// verification/resumption, so removing the primary need not remove the account.
func hardeningFixture(t *testing.T) (*auth.Service, *memstore.Store, auth.Principal, auth.Principal, *provider) {
	t.Helper()
	s, store, p := setup(t, auth.AutomaticProvisioning)
	primary, err := s.Authenticate(context.Background(), p, auth.Credentials{})
	if err != nil {
		t.Fatal(err)
	}
	backup := auth.Claims{Key: auth.Key{Provider: "github", Issuer: "trusted", Subject: "backup"}}
	if err = store.Link(context.Background(), primary.Session(), backup, time.Now()); err != nil {
		t.Fatal(err)
	}
	alternate, err := s.Resume(context.Background(), auth.SessionRecord{UserID: primary.User().ID, Key: backup.Key, AuthenticatedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	return s, store, primary, alternate, &provider{claims: auth.Claims{Key: auth.Key{Provider: "test", Issuer: "issuer", Subject: "new-method"}}}
}
func rejected(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, auth.ErrCredentials) && !errors.Is(err, auth.ErrUnknownIdentity) {
		t.Fatalf("revoked actor accepted or wrong error: %v", err)
	}
}
func queryFor(t *testing.T, raw string) url.Values {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("code", "verified-code")
	return q
}

func TestStalePrincipalSensitiveOperations(t *testing.T) {
	for _, mode := range []string{"unlink", "relink", "reassign", "revoke", "disabled"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			s, store, primary, backup, p := hardeningFixture(t)
			if mode == "revoke" {
				store.Revoke(primary.User().ID)
			} else if mode == "disabled" {
				store.Disable(primary.User().ID)
			} else {
				if err := s.Unlink(ctx, backup, primary.Identity().Key); err != nil {
					t.Fatal(err)
				}
				if mode == "relink" {
					if err := store.Link(ctx, backup.Session(), primary.Identity(), time.Now()); err != nil {
						t.Fatal(err)
					}
				}
				if mode == "reassign" {
					claims := auth.Claims{Key: auth.Key{Provider: "github", Issuer: "trusted", Subject: "other-user"}}
					other, err := store.Provision(ctx, claims)
					if err != nil {
						t.Fatal(err)
					}
					actor := auth.SessionRecord{UserID: other.ID, Key: claims.Key, AuthenticatedAt: time.Now()}
					if err = store.Link(ctx, actor, primary.Identity(), time.Now()); err != nil {
						t.Fatal(err)
					}
				}
			}
			check := func(err error) {
				t.Helper()
				if mode == "disabled" {
					if !errors.Is(err, auth.ErrDisabled) {
						t.Fatal(err)
					}
				} else {
					rejected(t, err)
				}
			}
			_, err := s.Resume(ctx, primary.Session())
			check(err)
			_, err = s.BeginLink(ctx, p, auth.Random(), primary)
			check(err)
			check(s.LinkCredentials(ctx, primary, p, auth.Credentials{}))
			check(s.Unlink(ctx, primary, backup.Identity().Key))
			if mode == "relink" || mode == "revoke" {
				freshProvider := &provider{claims: primary.Identity()}
				fresh, err := s.Authenticate(ctx, freshProvider, auth.Credentials{})
				if err != nil {
					t.Fatal(err)
				}
				if err = s.LinkCredentials(ctx, fresh, p, auth.Credentials{}); err != nil {
					t.Fatal("fresh authentication denied", err)
				}
			}
		})
	}
}

func TestAtomicActorCheckAgainstConcurrentUnlink(t *testing.T) {
	for _, operation := range []string{"link", "unlink", "browser"} {
		t.Run(operation, func(t *testing.T) {
			ctx := context.Background()
			base, store, primary, backup, p := hardeningFixture(t)
			entered, release := make(chan struct{}), make(chan struct{})
			hook := func() { close(entered); <-release }
			wrapped := &mutationStore{Store: store}
			if operation == "unlink" {
				wrapped.beforeUnlink = hook
			} else {
				wrapped.beforeLink = hook
			}
			transactions, _ := auth.NewMemoryTransactions(4)
			s, _ := auth.NewService(auth.Options{Store: wrapped, Transactions: transactions})
			result := make(chan error, 1)
			var q url.Values
			binding := auth.Random()
			if operation == "browser" {
				raw, err := s.BeginLink(ctx, p, binding, primary)
				if err != nil {
					t.Fatal(err)
				}
				q = queryFor(t, raw)
			}
			go func() {
				switch operation {
				case "link":
					result <- s.LinkCredentials(ctx, primary, p, auth.Credentials{})
				case "unlink":
					result <- s.Unlink(ctx, primary, backup.Identity().Key)
				case "browser":
					_, err := s.Complete(ctx, p, binding, q, primary)
					result <- err
				}
			}()
			<-entered
			err := base.Unlink(ctx, backup, primary.Identity().Key)
			close(release)
			if err != nil {
				t.Fatal(err)
			}
			rejected(t, <-result)
			if _, err = store.Find(ctx, backup.Identity().Key); err != nil {
				t.Fatal("remaining method lost", err)
			}
			if _, err = store.Find(ctx, p.claims.Key); !errors.Is(err, auth.ErrUnknownIdentity) {
				t.Fatal("unauthorized link committed", err)
			}
		})
	}
}

func TestBrowserLinkRevocation(t *testing.T) {
	for _, when := range []string{"before-callback", "during-exchange", "fresh-principal"} {
		t.Run(when, func(t *testing.T) {
			ctx := context.Background()
			s, store, primary, backup, p := hardeningFixture(t)
			binding := auth.Random()
			raw, err := s.BeginLink(ctx, p, binding, primary)
			if err != nil {
				t.Fatal(err)
			}
			q := queryFor(t, raw)
			if when == "before-callback" {
				if err = s.Unlink(ctx, backup, primary.Identity().Key); err != nil {
					t.Fatal(err)
				}
				_, err = s.Complete(ctx, p, binding, q, primary)
				rejected(t, err)
			}
			if when == "fresh-principal" {
				fresh, err := s.Authenticate(ctx, &provider{claims: primary.Identity()}, auth.Credentials{})
				if err != nil {
					t.Fatal(err)
				}
				_, err = s.Complete(ctx, p, binding, q, fresh)
				if !errors.Is(err, auth.ErrState) {
					t.Fatal("changed authentication accepted", err)
				}
			}
			if when == "during-exchange" {
				entered, release := make(chan struct{}), make(chan struct{})
				hooked := hookedProvider{provider: p, exchange: func() { close(entered); <-release }}
				done := make(chan error, 1)
				go func() { _, err := s.Complete(ctx, hooked, binding, q, primary); done <- err }()
				<-entered
				store.Revoke(primary.User().ID)
				close(release)
				rejected(t, <-done)
			}
			if _, err = store.Find(ctx, p.claims.Key); !errors.Is(err, auth.ErrUnknownIdentity) {
				t.Fatal("linked after revocation", err)
			}
			if _, err = s.Complete(ctx, p, binding, q, primary); !errors.Is(err, auth.ErrState) {
				t.Fatal("callback not spent", err)
			}
		})
	}
}

func TestCredentialRevocationDuringVerification(t *testing.T) {
	ctx := context.Background()
	s, store, primary, _, p := hardeningFixture(t)
	hooked := hookedProvider{provider: p, verify: func() { store.Revoke(primary.User().ID) }}
	rejected(t, s.LinkCredentials(ctx, primary, hooked, auth.Credentials{}))
}

type validatingStore struct {
	auth.UserStore
	err error
}

func (s validatingStore) ValidateSession(context.Context, auth.SessionRecord) error { return s.err }
func TestOptionalSessionValidation(t *testing.T) {
	ctx := context.Background()
	_, store, primary, _, _ := hardeningFixture(t)
	for _, err := range []error{nil, auth.ErrCredentials, auth.ErrUnavailable, errors.New("secret backend details")} {
		s, e := auth.NewService(auth.Options{Store: validatingStore{UserStore: store, err: err}})
		if e != nil {
			t.Fatal(e)
		}
		_, e = s.Resume(ctx, primary.Session())
		switch err {
		case nil:
			if e != nil {
				t.Fatal(e)
			}
		case auth.ErrCredentials, auth.ErrUnavailable:
			if !errors.Is(e, err) {
				t.Fatal(e)
			}
		default:
			if !errors.Is(e, auth.ErrInternal) {
				t.Fatal(e)
			}
		}
	}
}

func TestBrowserConfigurationRequired(t *testing.T) {
	store := memstore.New()
	for _, tx := range []auth.Transactions{nil, (*auth.MemoryTransactions)(nil)} {
		s, err := auth.NewService(auth.Options{Store: store, Transactions: tx})
		if err != nil {
			t.Fatal("credential-only construction", err)
		}
		p := &provider{}
		if _, err = s.Begin(context.Background(), p, auth.Random()); !errors.Is(err, auth.ErrConfiguration) || !strings.Contains(err.Error(), "require Transactions") {
			t.Fatal(err)
		}
		if _, err = s.BeginLink(context.Background(), p, auth.Random(), auth.Principal{}); !errors.Is(err, auth.ErrConfiguration) {
			t.Fatal(err)
		}
		if _, err = s.Complete(context.Background(), p, auth.Random(), url.Values{}, auth.Principal{}); !errors.Is(err, auth.ErrConfiguration) {
			t.Fatal(err)
		}
	}
}
func TestRevokedActorContract(t *testing.T) { authtest.RevokedActor(t, memstore.New()) }

type serializedTransactions struct{ auth.Transactions }

func (s serializedTransactions) Put(ctx context.Context, tx auth.Transaction) error {
	data, err := json.Marshal(tx)
	if err != nil {
		return err
	}
	var restored auth.Transaction
	if err = json.Unmarshal(data, &restored); err != nil {
		return err
	}
	return s.Transactions.Put(ctx, restored)
}
func TestSerializedBrowserLinkSession(t *testing.T) {
	ctx := context.Background()
	_, store, primary, _, p := hardeningFixture(t)
	memory, _ := auth.NewMemoryTransactions(4)
	service, err := auth.NewService(auth.Options{Store: store, Transactions: serializedTransactions{memory}})
	if err != nil {
		t.Fatal(err)
	}
	binding := auth.Random()
	raw, err := service.BeginLink(ctx, p, binding, primary)
	if err != nil {
		t.Fatal(err)
	}
	linked, err := service.Complete(ctx, p, binding, queryFor(t, raw), primary)
	if err != nil || linked.User() != primary.User() {
		t.Fatal("serialized timestamp changed session binding", err)
	}
}
