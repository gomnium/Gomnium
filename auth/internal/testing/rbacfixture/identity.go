// Package rbacfixture creates genuine Auth principals for RBAC unit tests.
package rbacfixture

import (
	"context"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/internal/testing/memstore"
	"github.com/google/uuid"
	"testing"
	"time"
)

func Principal(t *testing.T) (auth.Principal, *auth.Service, *memstore.Store) {
	t.Helper()
	return PrincipalID(t, uuid.NewString())
}
func PrincipalID(t *testing.T, id string) (auth.Principal, *auth.Service, *memstore.Store) {
	t.Helper()
	store := memstore.New()
	store.Add(id, "test-login", "test-only-unused")
	service, err := auth.NewService(auth.Options{Store: store})
	if err != nil {
		t.Fatal(err)
	}
	principal, err := service.Resume(context.Background(), auth.SessionRecord{UserID: id, Key: auth.Key{Provider: "local", Issuer: "local", Subject: id}, AuthenticatedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	return principal, service, store
}
