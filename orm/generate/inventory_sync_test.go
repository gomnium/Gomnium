package generate

import (
	"context"
	"testing"
	"time"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/rbac"
	"github.com/gomnium/gomnium/locale"
)

// This test crosses the real generator/Metadata/Service boundary; it does not
// introduce a second persistence implementation in production.
type inventoryStore struct{ state locale.State }

func (s *inventoryStore) Load(context.Context) (locale.State, error) { return s.state.Clone(), nil }
func (s *inventoryStore) Update(_ context.Context, fn func(*locale.State) error) error {
	next := s.state.Clone()
	if err := fn(&next); err != nil {
		return err
	}
	next.Version++
	s.state = next
	return nil
}

type inventoryAccount struct{ auth.UserStore }

func (inventoryAccount) Find(context.Context, auth.Key) (auth.User, error) {
	return auth.User{ID: "operator"}, nil
}

type inventoryPolicy struct{}

func (inventoryPolicy) Check(context.Context, auth.Principal, rbac.Match, []string) (bool, error) {
	return true, nil
}
func TestDiscoveredFieldRemovalBecomesObsoleteWithoutLosingTranslations(t *testing.T) {
	a, err := auth.NewService(auth.Options{Store: inventoryAccount{}})
	if err != nil {
		t.Fatal(err)
	}
	actor, err := a.Resume(t.Context(), auth.SessionRecord{UserID: "operator", Key: auth.Key{Provider: "local", Issuer: "local", Subject: "operator"}, AuthenticatedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	authorizer, err := rbac.New(inventoryPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	storage := &inventoryStore{state: locale.EmptyState()}
	storage.state.Languages["en"] = locale.Language{Tag: "en", Name: "English", Enabled: true, Default: true}
	storage.state.Languages["de"] = locale.Language{Tag: "de", Name: "German", Enabled: true}
	service, err := locale.NewService(locale.Options{Store: storage, Authorizer: authorizer, Permissions: locale.Permissions{Read: "locale:read", Languages: "locale:languages", Sync: "locale:sync", Edit: "locale:edit", Review: "locale:review", Publish: "locale:publish", Machine: "locale:machine"}})
	if err != nil {
		t.Fatal(err)
	}
	reconcile := func(source string) locale.SyncReport {
		t.Helper()
		descriptors := inventory(t, source, &ModelLocalization{ID: "employee", Language: "en", Title: "Employee", DiscoverFields: true})
		m := &locale.Metadata{}
		if err := m.Register(descriptors...); err != nil {
			t.Fatal(err)
		}
		report, err := service.Sync(t.Context(), actor, m)
		if err != nil {
			t.Fatal(err)
		}
		return report
	}
	reconcile("FirstName string; Removed string")
	key := "models.employee.fields.removed.label"
	revision := storage.state.Messages[key].Revision
	if err = service.Edit(t.Context(), actor, storage.state.Version, key, "de", revision, locale.Forms{Other: "Entfernt"}); err != nil {
		t.Fatal(err)
	}
	report := reconcile("FirstName string; Added string")
	if len(report.Added) != 1 || len(report.Obsolete) != 1 || report.Obsolete[0] != key {
		t.Fatal(report)
	}
	if !storage.state.Messages[key].Obsolete || storage.state.Translations[locale.Pair{Key: key, Language: "de"}].Content.Other != "Entfernt" {
		t.Fatal("removed model field destroyed a translation")
	}
}
