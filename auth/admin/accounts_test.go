package admin

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/internal/testing/memstore"
	"github.com/gomnium/gomnium/auth/internal/testing/rbacfixture"
	"github.com/gomnium/gomnium/auth/rbac"
	"github.com/google/uuid"
)

type grants map[string]bool

func (g grants) Check(_ context.Context, _ auth.Principal, mode rbac.Match, keys []string) (bool, error) {
	if mode != rbac.All {
		return false, rbac.ErrInvalid
	}
	for _, k := range keys {
		if !g[k] {
			return false, nil
		}
	}
	return true, nil
}

type directoryStub struct{ InactivityStore }

func (*directoryStub) Summary(context.Context) (Summary, error) {
	return Summary{Totals: Totals{All: 1}}, nil
}
func (*directoryStub) Detail(_ context.Context, id uuid.UUID) (Detail, error) {
	return Detail{Account: Account{ID: id.String()}}, nil
}

type hasher struct{}

func (hasher) Hash(context.Context, string) (string, error)                               { return "encoded", nil }
func (*fixtureAccounts) UpdateLocalProfile(context.Context, string, string, string) error { return nil }
func (*fixtureAccounts) ResetLocalPassword(context.Context, string, string) error         { return nil }

func (s *fixtureAccounts) CreateLocal(_ context.Context, login, hash string) (auth.User, error) {
	s.createdLogin, s.createdHash = login, hash
	return auth.User{ID: uuid.NewString()}, nil
}

type fixtureAccounts struct {
	createdLogin, createdHash string
	*memstore.Store
	statusCalls int
}

func (s *fixtureAccounts) RevokeSessions(_ context.Context, id string) error {
	s.Revoke(id)
	return nil
}
func (s *fixtureAccounts) SetDisabled(context.Context, string, bool) error {
	s.statusCalls++
	return nil
}

func TestAccountAdministrationPermissionsAndRevocation(t *testing.T) {
	ctx := t.Context()
	operator, identity, identities := rbacfixture.Principal(t)
	target := uuid.New()
	identities.Add(target.String(), "second", "unused")
	first := auth.SessionRecord{UserID: target.String(), Key: auth.Key{Provider: "local", Issuer: "local", Subject: target.String()}, AuthenticatedAt: time.Now()}
	second := first
	second.AuthenticatedAt = time.Now()
	for _, r := range []auth.SessionRecord{first, second} {
		if _, err := identity.Resume(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	policy := grants{"settings:read": true}
	authorizer, err := rbac.New(policy)
	if err != nil {
		t.Fatal(err)
	}
	store := &fixtureAccounts{Store: identities}
	directory := &directoryStub{}
	s, err := New(directory, store, authorizer, hasher{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Summary(ctx, operator); !errors.Is(err, rbac.ErrDenied) {
		t.Fatal("monitor permission opened accounts", err)
	}
	policy[ReadPermission] = true
	if err := s.CreateLocal(ctx, operator, "alice", "test password"); !errors.Is(err, rbac.ErrDenied) || store.createdLogin != "" {
		t.Fatal("read permission allowed provisioning")
	}
	policy[CreatePermission] = true
	if err := s.CreateLocal(ctx, operator, "  alice  ", "test password"); err != nil || store.createdLogin != "alice" || store.createdHash != "encoded" {
		t.Fatal("provisioning did not send the encoded credential", err)
	}
	if err := s.CreateLocal(ctx, operator, " ", "test password"); !errors.Is(err, ErrInvalid) {
		t.Fatal("accepted empty login")
	}

	if _, err := s.Detail(ctx, auth.Principal{}, target); !errors.Is(err, rbac.ErrUnauthenticated) {
		t.Fatal(err)
	}
	if out, err := s.Summary(ctx, operator); err != nil || out.Totals.All != 1 {
		t.Fatal(out, err)
	}
	if _, err := s.Detail(ctx, operator, uuid.Nil); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if err := s.RevokeSessions(ctx, operator, target); !errors.Is(err, rbac.ErrDenied) {
		t.Fatal("view-only user could revoke", err)
	}
	if err := s.SetDisabled(ctx, operator, target, true); !errors.Is(err, rbac.ErrDenied) {
		t.Fatal("view-only user could disable", err)
	}
	policy[RevokePermission] = true
	if err := s.RevokeSessions(ctx, operator, target); err != nil {
		t.Fatal(err)
	}
	for _, r := range []auth.SessionRecord{first, second} {
		if _, err := identity.Resume(ctx, r); err == nil {
			t.Fatal("revoked session still active")
		}
	}
	if _, err := identity.Resume(ctx, operator.Session()); err != nil {
		t.Fatal("other account was revoked", err)
	}
	policy[StatusPermission] = true
	if err := s.SetDisabled(ctx, operator, uuid.MustParse(operator.User().ID), true); !errors.Is(err, auth.ErrConflict) {
		t.Fatal(err)
	}
	if err := s.SetDisabled(ctx, operator, target, true); err != nil || store.statusCalls != 1 {
		t.Fatal(err, store.statusCalls)
	}
}
