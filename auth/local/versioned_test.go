package local_test

import (
	"context"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/internal/testing/memstore"
	"github.com/gomnium/gomnium/auth/local"
	"testing"
)

type versioned struct{ *memstore.Store }

func (s versioned) VersionedCredential(ctx context.Context, login string) (auth.User, string, string, error) {
	u, h, e := s.Store.Credential(ctx, login)
	return u, h, "opaque-revision", e
}
func TestVersionedCredentialEvidence(t *testing.T) {
	s := versioned{memstore.New()}
	p, e := local.New(local.Options{Store: s, Params: &params})
	if e != nil {
		t.Fatal(e)
	}
	h, e := p.Hash(t.Context(), "a long test password")
	if e != nil {
		t.Fatal(e)
	}
	s.Add("42", "login", h)
	c, e := p.Verify(t.Context(), auth.Credentials{Identifier: "login", Password: "a long test password"})
	if e != nil || c.CredentialVersion != "opaque-revision" {
		t.Fatal(c.CredentialVersion, e)
	}
}
