package auth_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/authtest"
	"github.com/gomnium/gomnium/auth/internal/testing/memstore"
	"github.com/gomnium/gomnium/registry"
)

type provider struct {
	claims auth.Claims
	err    error
}

func (*provider) Name() string     { return "test" }
func (p *provider) FlowID() string { return "flow" }
func (p *provider) AuthorizationURL(tx auth.Transaction) string {
	return "https://issuer.example?state=" + tx.State
}
func (p *provider) Exchange(context.Context, auth.Transaction, url.Values) (auth.Claims, error) {
	return p.claims, p.err
}
func (p *provider) Verify(context.Context, auth.Credentials) (auth.Claims, error) {
	return p.claims, p.err
}
func claims() auth.Claims {
	return auth.Claims{Key: auth.Key{Provider: "test", Issuer: "issuer", Subject: "subject"}, Profile: auth.Profile{Email: "old@example.test", Groups: []string{"group"}}}
}
func setup(t *testing.T, policy auth.ProvisionPolicy) (*auth.Service, *memstore.Store, *provider) {
	t.Helper()
	store := memstore.New()
	tx, _ := auth.NewMemoryTransactions(100)
	s, e := auth.NewService(auth.Options{Store: store, Transactions: tx, Provision: policy, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if e != nil {
		t.Fatal(e)
	}
	return s, store, &provider{claims: claims()}
}
func TestRegistry(t *testing.T) {
	name := "core-test"
	f := func(int) (auth.Provider, error) { return &provider{}, nil }
	if e := auth.Register("!", f, nil); !errors.Is(e, registry.ErrInvalidName) {
		t.Fatal(e)
	}
	if e := auth.Register[int]("nil", nil, nil); !errors.Is(e, registry.ErrInvalidFactory) {
		t.Fatal(e)
	}
	if e := auth.Register(name, f, nil); e != nil {
		t.Fatal(e)
	}
	if e := auth.Register("CORE-TEST", f, nil); !errors.Is(e, registry.ErrDuplicate) {
		t.Fatal(e)
	}
	if _, e := auth.New("absent", 0); !errors.Is(e, registry.ErrNotFound) {
		t.Fatal(e)
	}
	if _, e := auth.New(name, "bad"); e == nil {
		t.Fatal("type")
	}
	if _, e := auth.New(name, 0); !errors.Is(e, auth.ErrInvalidProvider) {
		t.Fatal(e)
	}
	auth.MustRegister("test", f, nil)
	a, e := auth.New("TEST", 0)
	if e != nil {
		t.Fatal(e)
	}
	b, _ := auth.New("test", 0)
	if a == b {
		t.Fatal("shared instance")
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, e := auth.New("test", 0); e != nil {
				t.Error(e)
			}
		})
	}
	wg.Wait()
	if len(auth.Providers()) == 0 {
		t.Fatal("names")
	}
	if e := auth.Register("typed-nil", func(int) (auth.Provider, error) { return (*provider)(nil), nil }, nil); e != nil {
		t.Fatal(e)
	}
	if _, e := auth.New("typed-nil", 0); !errors.Is(e, auth.ErrInvalidProvider) {
		t.Fatal(e)
	}
}
func TestIdentity(t *testing.T) {
	c := claims()
	if c.Validate() != nil {
		t.Fatal("valid")
	}
	for _, change := range []func(*auth.Claims){func(c *auth.Claims) { c.Key.Subject = "" }, func(c *auth.Claims) { c.Key.Issuer = "" }, func(c *auth.Claims) { c.Key.Provider = "Upper" }, func(c *auth.Claims) { c.Key.Subject = "a\n" }, func(c *auth.Claims) { c.Profile.Email = ""; c.Profile.EmailVerified = true }, func(c *auth.Claims) { c.Profile.Groups = make([]string, 129) }, func(c *auth.Claims) { c.Profile.Groups = []string{"\x00"} }} {
		v := claims()
		change(&v)
		if v.Validate() == nil {
			t.Fatal("invalid accepted")
		}
	}
	for _, v := range []any{nil, (*provider)(nil), (func())(nil), map[string]string(nil), []int(nil), (chan int)(nil)} {
		if !auth.Nil(v) {
			t.Fatal("nil")
		}
	}
	if auth.Nil(0) {
		t.Fatal("non-nil")
	}
}
func TestResolveProfilesAndProvision(t *testing.T) {
	ctx := context.Background()
	s, store, p := setup(t, nil)
	if _, e := s.Authenticate(ctx, p, auth.Credentials{}); !errors.Is(e, auth.ErrProvisioning) {
		t.Fatal(e)
	}
	s, store, p = setup(t, auth.AutomaticProvisioning)
	first, e := s.Authenticate(ctx, p, auth.Credentials{})
	if e != nil {
		t.Fatal(e)
	}
	if !first.Valid() || first.AuthenticatedAt().IsZero() {
		t.Fatal("principal")
	}
	copy := first.Identity()
	copy.Profile.Groups[0] = "changed"
	if first.Identity().Profile.Groups[0] != "group" {
		t.Fatal("alias")
	}
	p.claims.Profile.Email = "new@example.test"
	next, e := s.Authenticate(ctx, p, auth.Credentials{})
	if e != nil || next.User() != first.User() || store.Profile(p.claims.Key).Email != "new@example.test" {
		t.Fatal("sync", e)
	}
	p.claims.Key.Subject = "different"
	third, e := s.Authenticate(ctx, p, auth.Credentials{})
	if e != nil || third.User() == first.User() {
		t.Fatal("email merged")
	}
	if _, e = s.Resume(ctx, first.Session()); e != nil {
		t.Fatal(e)
	}
	bad := first.Session()
	bad.UserID = third.User().ID
	if _, e = s.Resume(ctx, bad); !errors.Is(e, auth.ErrCredentials) {
		t.Fatal(e)
	}
	store.Disable(first.User().ID)
	if _, e = s.Resume(ctx, first.Session()); !errors.Is(e, auth.ErrDisabled) {
		t.Fatal(e)
	}
	p.claims = first.Identity()
	if _, e = s.Authenticate(ctx, p, auth.Credentials{}); !errors.Is(e, auth.ErrDisabled) {
		t.Fatal(e)
	}
	if _, e = s.Authenticate(ctx, nil, auth.Credentials{}); !errors.Is(e, auth.ErrInvalidProvider) {
		t.Fatal(e)
	}
	p.err = errors.New("secret")
	if _, e = s.Authenticate(ctx, p, auth.Credentials{}); !errors.Is(e, auth.ErrInternal) || e.Error() == "secret" {
		t.Fatal(e)
	}
	p.err = nil
	p.claims.Key.Provider = "other"
	if _, e = s.Authenticate(ctx, p, auth.Credentials{}); !errors.Is(e, auth.ErrToken) {
		t.Fatal(e)
	}
	s, _, p = setup(t, func(context.Context, auth.Claims) error { return errors.New("deny") })
	if _, e = s.Authenticate(ctx, p, auth.Credentials{}); !errors.Is(e, auth.ErrProvisioning) {
		t.Fatal(e)
	}
}
func TestFlowsAndLinking(t *testing.T) {
	ctx := context.Background()
	s, store, p := setup(t, auth.AutomaticProvisioning)
	binding := auth.Random()
	start := func(link bool, current auth.Principal) url.Values {
		t.Helper()
		var raw string
		var e error
		if link {
			raw, e = s.BeginLink(ctx, p, binding, current)
		} else {
			raw, e = s.Begin(ctx, p, binding)
		}
		if e != nil {
			t.Fatal(e)
		}
		u, _ := url.Parse(raw)
		q := u.Query()
		q.Set("code", "test-code")
		return q
	}
	q := start(false, auth.Principal{})
	if _, e := s.Complete(ctx, p, "wrong", q, auth.Principal{}); !errors.Is(e, auth.ErrState) {
		t.Fatal(e)
	}
	user, e := s.Complete(ctx, p, binding, q, auth.Principal{})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.Complete(ctx, p, binding, q, user); !errors.Is(e, auth.ErrState) {
		t.Fatal("replay", e)
	}
	if e = s.Unlink(ctx, user, p.claims.Key); !errors.Is(e, auth.ErrLastMethod) {
		t.Fatal(e)
	}
	p.claims.Key.Subject = "new"
	q = start(true, user)
	if _, e = s.Complete(ctx, p, binding, q, auth.Principal{}); !errors.Is(e, auth.ErrRecent) {
		t.Fatal(e)
	}
	q = start(true, user)
	linked, e := s.Complete(ctx, p, binding, q, user)
	if e != nil || linked.User() != user.User() {
		t.Fatal(e)
	}
	if e = s.LinkCredentials(ctx, user, p, auth.Credentials{}); !errors.Is(e, auth.ErrConflict) {
		t.Fatal(e)
	}
	if e = s.Unlink(ctx, user, p.claims.Key); e != nil {
		t.Fatal(e)
	}
	p.claims.Key.Subject = "credential"
	if e = s.LinkCredentials(ctx, user, p, auth.Credentials{}); e != nil {
		t.Fatal(e)
	}
	if e = s.LinkCredentials(ctx, user, nil, auth.Credentials{}); !errors.Is(e, auth.ErrInvalidProvider) {
		t.Fatal(e)
	}
	if _, e = s.BeginLink(ctx, p, binding, auth.Principal{}); !errors.Is(e, auth.ErrRecent) {
		t.Fatal(e)
	}
	store.Disable(user.User().ID)
	if e = s.Unlink(ctx, user, p.claims.Key); !errors.Is(e, auth.ErrDisabled) {
		t.Fatal(e)
	}
	if _, e = s.Begin(ctx, nil, binding); !errors.Is(e, auth.ErrInvalidProvider) {
		t.Fatal(e)
	}
	if _, e = s.Begin(ctx, p, "short"); !errors.Is(e, auth.ErrState) {
		t.Fatal(e)
	}
	if _, e = s.Complete(ctx, nil, binding, q, user); !errors.Is(e, auth.ErrInvalidProvider) {
		t.Fatal(e)
	}
	if _, e = s.Complete(ctx, p, binding, url.Values{}, user); !errors.Is(e, auth.ErrState) {
		t.Fatal(e)
	}
	for _, kind := range []string{"error", "code", "provider", "exchange"} {
		q = start(false, user)
		switch kind {
		case "error":
			q.Set("error", "access_denied")
		case "code":
			q.Del("code")
		case "provider":
			p.claims.Key.Provider = "other"
		case "exchange":
			p.err = auth.ErrUnavailable
		}
		if _, e = s.Complete(ctx, p, binding, q, user); e == nil {
			t.Fatal(kind)
		}
		p.err = nil
		p.claims.Key.Provider = "test"
	}
}
func TestTransactions(t *testing.T) {
	ctx := context.Background()
	if _, e := auth.NewMemoryTransactions(0); e == nil {
		t.Fatal("capacity")
	}
	m, _ := auth.NewMemoryTransactions(1)
	tx := auth.Transaction{State: auth.Random(), Binding: auth.Random(), Provider: "test", Expires: time.Now().Add(time.Minute)}
	if e := m.Put(ctx, tx); e != nil {
		t.Fatal(e)
	}
	if e := m.Put(ctx, tx); !errors.Is(e, auth.ErrUnavailable) {
		t.Fatal(e)
	}
	if _, e := m.Take(ctx, tx.State, tx.Binding, "wrong"); !errors.Is(e, auth.ErrState) {
		t.Fatal(e)
	}
	if _, e := m.Take(ctx, tx.State, tx.Binding, tx.Provider); e != nil {
		t.Fatal(e)
	}
	if e := m.Put(ctx, auth.Transaction{}); !errors.Is(e, auth.ErrState) {
		t.Fatal(e)
	}
	tx.Expires = time.Now().Add(time.Millisecond)
	m.Put(ctx, tx)
	time.Sleep(3 * time.Millisecond)
	if _, e := m.Take(ctx, tx.State, tx.Binding, tx.Provider); !errors.Is(e, auth.ErrExpired) {
		t.Fatal(e)
	}
	m.Put(ctx, tx)
	tx.Expires = time.Now().Add(time.Minute)
	m.Put(ctx, tx)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if e := m.Put(cancelled, tx); !errors.Is(e, auth.ErrUnavailable) {
		t.Fatal(e)
	}
	if _, e := m.Take(cancelled, tx.State, tx.Binding, tx.Provider); !errors.Is(e, auth.ErrUnavailable) {
		t.Fatal(e)
	}
}
func TestStore(t *testing.T) { authtest.Store(t, func() auth.UserStore { return memstore.New() }) }
func TestConfiguration(t *testing.T) {
	if _, e := auth.NewService(auth.Options{}); e == nil {
		t.Fatal("store")
	}
	s, _, _ := setup(t, nil)
	for _, r := range []auth.SessionRecord{{}, {UserID: "x", AuthenticatedAt: time.Now().Add(time.Hour)}} {
		if _, e := s.Resume(context.Background(), r); e == nil {
			t.Fatal("session")
		}
	}
}

type failingStore struct {
	auth.UserStore
	findErr, syncErr, userErr, provisionErr, linkErr error
	empty                                            bool
}

func (s failingStore) Find(c context.Context, k auth.Key) (auth.User, error) {
	if s.findErr != nil {
		return auth.User{}, s.findErr
	}
	if s.empty {
		return auth.User{}, nil
	}
	return s.UserStore.Find(c, k)
}
func (s failingStore) User(c context.Context, id string) (auth.User, error) {
	if s.userErr != nil {
		return auth.User{}, s.userErr
	}
	return s.UserStore.User(c, id)
}
func (s failingStore) Sync(c context.Context, id string, v auth.Claims, at time.Time) error {
	if s.syncErr != nil {
		return s.syncErr
	}
	return s.UserStore.Sync(c, id, v, at)
}
func (s failingStore) Provision(c context.Context, v auth.Claims) (auth.User, error) {
	if s.provisionErr != nil {
		return auth.User{}, s.provisionErr
	}
	return s.UserStore.Provision(c, v)
}
func (s failingStore) Link(c context.Context, actor auth.SessionRecord, v auth.Claims, at time.Time) error {
	if s.linkErr != nil {
		return s.linkErr
	}
	return s.UserStore.Link(c, actor, v, at)
}
func TestStoreFailuresAndConcurrentLinks(t *testing.T) {
	ctx := context.Background()
	base, store, p := setup(t, auth.AutomaticProvisioning)
	principal, e := base.Authenticate(ctx, p, auth.Credentials{})
	if e != nil {
		t.Fatal(e)
	}
	for _, f := range []failingStore{{UserStore: store, findErr: auth.ErrUnavailable}, {UserStore: store, empty: true}, {UserStore: store, syncErr: auth.ErrConflict}, {UserStore: store, findErr: auth.ErrUnknownIdentity, provisionErr: auth.ErrUnavailable}, {UserStore: store, findErr: auth.ErrUnknownIdentity, provisionErr: auth.ErrConflict}} {
		tx, _ := auth.NewMemoryTransactions(10)
		s, _ := auth.NewService(auth.Options{Store: f, Transactions: tx, Provision: auth.AutomaticProvisioning})
		if _, e := s.Authenticate(ctx, p, auth.Credentials{}); e == nil {
			t.Fatal("store failure")
		}
		if f.findErr != nil {
			if _, e := s.Resume(ctx, principal.Session()); e == nil {
				t.Fatal("resume failure")
			}
		}
	}
	tx, _ := auth.NewMemoryTransactions(10)
	s, _ := auth.NewService(auth.Options{Store: failingStore{UserStore: store, findErr: auth.ErrUnavailable}, Transactions: tx})
	if e := s.Unlink(ctx, principal, p.claims.Key); !errors.Is(e, auth.ErrUnavailable) {
		t.Fatal(e)
	}
	p.claims.Key.Subject = ""
	if _, e := base.Authenticate(ctx, p, auth.Credentials{}); !errors.Is(e, auth.ErrToken) {
		t.Fatal(e)
	}
	if e := base.LinkCredentials(ctx, principal, p, auth.Credentials{}); !errors.Is(e, auth.ErrToken) {
		t.Fatal(e)
	}
	if e := base.LinkCredentials(ctx, auth.Principal{}, p, auth.Credentials{}); !errors.Is(e, auth.ErrRecent) {
		t.Fatal(e)
	}
	p.err = auth.ErrCredentials
	if e := base.LinkCredentials(ctx, principal, p, auth.Credentials{}); !errors.Is(e, auth.ErrCredentials) {
		t.Fatal(e)
	}
	p.err = nil
	p.claims = claims()
	p.claims.Key.Provider = "other"
	if e := base.LinkCredentials(ctx, principal, p, auth.Credentials{}); !errors.Is(e, auth.ErrToken) {
		t.Fatal(e)
	}
	p.claims = claims()
	p.claims.Key.Subject = "shared"
	var wg sync.WaitGroup
	wins := make(chan bool, 16)
	for range 16 {
		wg.Go(func() {
			e := base.LinkCredentials(ctx, principal, p, auth.Credentials{})
			if e != nil && !errors.Is(e, auth.ErrConflict) {
				t.Error(e)
			}
			wins <- e == nil
		})
	}
	wg.Wait()
	close(wins)
	count := 0
	for win := range wins {
		if win {
			count++
		}
	}
	if count != 1 {
		t.Fatal("non-atomic linking", count)
	}
}
func TestTransactionLimitsAndPruning(t *testing.T) {
	ctx := context.Background()
	m, _ := auth.NewMemoryTransactions(2)
	tx := auth.Transaction{State: auth.Random(), Binding: auth.Random(), Provider: "test", Expires: time.Now().Add(time.Millisecond)}
	m.Put(ctx, tx)
	if e := m.Put(ctx, tx); !errors.Is(e, auth.ErrConflict) {
		t.Fatal(e)
	}
	time.Sleep(3 * time.Millisecond)
	tx.Expires = time.Now().Add(time.Minute)
	if e := m.Put(ctx, tx); e != nil {
		t.Fatal("prune", e)
	}
	tx.State = auth.Random()
	m.Put(ctx, tx)
	store := memstore.New()
	s, _ := auth.NewService(auth.Options{Store: store, Transactions: m})
	if _, e := s.Begin(ctx, &provider{}, auth.Random()); !errors.Is(e, auth.ErrUnavailable) {
		t.Fatal(e)
	}
}

func TestAuditPrivacy(t *testing.T) {
	var buffer strings.Builder
	store := memstore.New()
	tx, _ := auth.NewMemoryTransactions(4)
	s, _ := auth.NewService(auth.Options{Store: store, Transactions: tx, Provision: auth.AutomaticProvisioning, Logger: slog.New(slog.NewJSONHandler(&buffer, nil))})
	p := &provider{claims: claims()}
	p.claims.Profile.Email = "private@example.test"
	if _, e := s.Authenticate(context.Background(), p, auth.Credentials{Password: "plaintext-secret"}); e != nil {
		t.Fatal(e)
	}
	p.err = fmt.Errorf("upstream secret: %s", "access-token-secret")
	s.Authenticate(context.Background(), p, auth.Credentials{})
	p.err = auth.ErrUnavailable
	s.Authenticate(context.Background(), p, auth.Credentials{})
	for _, secret := range []string{"plaintext-secret", "access-token-secret", "private@example.test", "subject"} {
		if strings.Contains(buffer.String(), secret) {
			t.Fatal("sensitive audit data")
		}
	}
	if !strings.Contains(buffer.String(), "authentication_success") || !strings.Contains(buffer.String(), "provider_unavailable") {
		t.Fatal("missing audit event")
	}
}

func TestProfileValidation(t *testing.T) {
	for _, profile := range []auth.Profile{{Email: "invalid"}, {Email: "Name <user@example.test>"}, {PictureURL: "javascript:alert(1)"}, {PictureURL: "https://user:secret@example.test/picture"}, {PictureURL: "https://example.test/image"}} {
		c := claims()
		c.Profile = profile
		err := c.Validate()
		if profile.PictureURL == "https://example.test/image" {
			if err != nil {
				t.Fatal(err)
			}
		} else if !errors.Is(err, auth.ErrToken) {
			t.Fatal("profile validation", err)
		}
	}
}

func TestConcurrentStore(t *testing.T) { authtest.ConcurrentStore(t, memstore.New()) }
