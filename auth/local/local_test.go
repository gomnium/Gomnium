package local_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/alexedwards/argon2id"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/authtest"
	"github.com/gomnium/gomnium/auth/internal/testing/memstore"
	"github.com/gomnium/gomnium/auth/local"
)

var params = argon2id.Params{Memory: 19 * 1024, Iterations: 2, Parallelism: 1, SaltLength: 16, KeyLength: 32}

func TestCredentials(t *testing.T) {
	authtest.Credentials(t, func(t *testing.T) (auth.CredentialProvider, auth.Credentials, auth.Credentials, auth.Key) {
		s := memstore.New()
		p, e := local.New(local.Options{Store: s, Params: &params, ConcurrentWork: 4})
		if e != nil {
			t.Fatal(e)
		}
		hash, e := p.Hash(context.Background(), "a long test password")
		if e != nil {
			t.Fatal(e)
		}
		s.Add("42", "ExactLogin", hash)
		return p, auth.Credentials{Identifier: "ExactLogin", Password: "a long test password"}, auth.Credentials{Identifier: "ExactLogin", Password: "wrong"}, auth.Key{Provider: "local", Issuer: "local", Subject: "42"}
	})
}
func TestPasswords(t *testing.T) {
	ctx := context.Background()
	s := memstore.New()
	p, e := local.New(local.Options{Store: s, Params: &params})
	if e != nil {
		t.Fatal(e)
	}
	a, e := p.Hash(ctx, "a long test password")
	if e != nil {
		t.Fatal(e)
	}
	b, _ := p.Hash(ctx, "a long test password")
	if a == b {
		t.Fatal("salt reused")
	}
	if needs, e := p.NeedsRehash(a); e != nil || needs {
		t.Fatal("rehash", e)
	}
	up := params
	up.Iterations = 3
	newProvider, e := local.New(local.Options{Store: s, Params: &up})
	if e != nil {
		t.Fatal(e)
	}
	if needs, e := newProvider.NeedsRehash(a); e != nil || !needs {
		t.Fatal("upgrade", e)
	}
	s.Add("42", "Login", a)
	for _, login := range []string{"unknown", "login"} {
		if _, e = p.Verify(ctx, auth.Credentials{Identifier: login, Password: "a long test password"}); !errors.Is(e, auth.ErrCredentials) {
			t.Fatal(e)
		}
	}
	s.Add("42", "Login", b)
	s.Disable("42")
	if _, e = p.Verify(ctx, auth.Credentials{Identifier: "Login", Password: "a long test password"}); !errors.Is(e, auth.ErrCredentials) {
		t.Fatal(e)
	}
	s.Add("42", "Login", "corrupt")
	if _, e = p.Verify(ctx, auth.Credentials{Identifier: "Login", Password: "password"}); !errors.Is(e, auth.ErrCredentials) {
		t.Fatal(e)
	}
	for _, h := range []string{"", strings.Repeat("a", 513), "$argon2id$v=19$m=4294967295,t=2,p=1$c2FsdA$a2V5", "$argon2id$v=19$m=1,t=0,p=0$c2FsdA$a2V5"} {
		if _, e = p.NeedsRehash(h); !errors.Is(e, auth.ErrCredentials) {
			t.Fatal(e)
		}
	}
	for _, password := range []string{"", "short", strings.Repeat("a", 1025)} {
		if _, e = p.Hash(ctx, password); !errors.Is(e, auth.ErrCredentials) {
			t.Fatal(e)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, e = p.Hash(cancelled, "a long test password"); !errors.Is(e, auth.ErrUnavailable) {
		t.Fatal(e)
	}
	if _, e = p.Verify(cancelled, auth.Credentials{Identifier: "Login", Password: "long password"}); !errors.Is(e, auth.ErrUnavailable) {
		t.Fatal(e)
	}
}
func TestOptions(t *testing.T) {
	s := memstore.New()
	for _, o := range []local.Options{{}, {Store: s, ConcurrentWork: -1}, {Store: s, ConcurrentWork: 17}, {Store: s, Params: &argon2id.Params{}}} {
		if _, e := local.New(o); !errors.Is(e, auth.ErrConfiguration) {
			t.Fatal(e)
		}
	}
	p, e := local.New(local.Options{Store: s})
	if e != nil {
		t.Fatal(e)
	}
	if p.Name() != "local" {
		t.Fatal("name")
	}
}
func BenchmarkPassword(b *testing.B) {
	s := memstore.New()
	p, _ := local.New(local.Options{Store: s})
	b.ResetTimer()
	for range b.N {
		if _, e := p.Hash(context.Background(), "benchmark password"); e != nil {
			b.Fatal(e)
		}
	}
}

func TestPasswordChangeAndRehash(t *testing.T) {
	ctx := context.Background()
	s := memstore.New()
	p, _ := local.New(local.Options{Store: s, Params: &params})
	hash, _ := p.Hash(ctx, "old disposable password")
	s.Add("42", "login", hash)
	up := params
	up.Iterations = 3
	newProvider, _ := local.New(local.Options{Store: s, Params: &up})
	c, e := newProvider.Verify(ctx, auth.Credentials{Identifier: "login", Password: "old disposable password"})
	if e != nil || !c.Rehash {
		t.Fatal("rehash metadata", e)
	}
	hash, _ = newProvider.Hash(ctx, "new disposable password")
	s.Add("42", "login", hash)
	if _, e = newProvider.Verify(ctx, auth.Credentials{Identifier: "login", Password: "old disposable password"}); !errors.Is(e, auth.ErrCredentials) {
		t.Fatal("old password retained", e)
	}
	c, e = newProvider.Verify(ctx, auth.Credentials{Identifier: "login", Password: "new disposable password"})
	if e != nil || c.Rehash {
		t.Fatal("password change", e)
	}
	fromRegistry, e := auth.New("LOCAL", local.Options{Store: s, Params: &params})
	if e != nil || fromRegistry.Name() != "local" {
		t.Fatal("registry", e)
	}
}

func TestLocalIdentityCannotMove(t *testing.T) {
	ctx := context.Background()
	store := memstore.New()
	p, _ := local.New(local.Options{Store: store, Params: &params})
	hash, _ := p.Hash(ctx, "test-only long password")
	store.Add("42", "first", hash)
	store.Add("43", "other", hash)
	tx, _ := auth.NewMemoryTransactions(4)
	service, _ := auth.NewService(auth.Options{Store: store, Transactions: tx})
	principal, e := service.Resume(ctx, auth.SessionRecord{UserID: "42", Key: auth.Key{Provider: "local", Issuer: "local", Subject: "42"}, AuthenticatedAt: time.Now()})
	if e != nil {
		t.Fatal(e)
	}
	if e = service.LinkCredentials(ctx, principal, p, auth.Credentials{Identifier: "other", Password: "test-only long password"}); !errors.Is(e, auth.ErrConflict) {
		t.Fatal("local account transfer", e)
	}
}

func TestLocalOnlyService(t *testing.T) {
	store := memstore.New()
	p, err := local.New(local.Options{Store: store, Params: &params})
	if err != nil {
		t.Fatal(err)
	}
	hash, err := p.Hash(context.Background(), "local-only test password")
	if err != nil {
		t.Fatal(err)
	}
	store.Add("local-user", "login", hash)
	service, err := auth.NewService(auth.Options{Store: store})
	if err != nil {
		t.Fatal(err)
	}
	principal, err := service.Authenticate(context.Background(), p, auth.Credentials{Identifier: "login", Password: "local-only test password"})
	if err != nil || principal.User().ID != "local-user" {
		t.Fatal(err)
	}
}
