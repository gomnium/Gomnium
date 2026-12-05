package navigation

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/gomnium/gomnium/application"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/apikey"
	"github.com/gomnium/gomnium/auth/rbac"
)

type users struct{ auth.UserStore }

func (users) User(_ context.Context, id string) (auth.User, error) { return auth.User{ID: id}, nil }
func (users) Find(_ context.Context, k auth.Key) (auth.User, error) {
	return auth.User{ID: k.Subject}, nil
}

func principal(t *testing.T, provider string) auth.Principal {
	t.Helper()
	s, err := auth.NewService(auth.Options{Store: users{}})
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Resume(t.Context(), auth.SessionRecord{UserID: "reader", Key: auth.Key{Provider: provider, Issuer: provider, Subject: "reader"}, AuthenticatedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

type pageSource map[string][]application.Page

func (s pageSource) Pages(context.Context, map[string][]application.Page) (map[string][]application.Page, error) {
	return s, nil
}

type grants map[string]bool

func (g grants) Check(_ context.Context, _ auth.Principal, _ rbac.Match, keys []string) (bool, error) {
	return len(keys) == 1 && g[keys[0]], nil
}

func TestSessionAndMenuUseTheSameCurrentGrants(t *testing.T) {
	p := principal(t, "local")
	source := pageSource{
		"library":                   {{ID: "books", Grant: "page:books", Permission: "catalog:read"}, {ID: "unregistered", Permission: "catalog:read"}},
		application.StandalonePages: {{ID: "map", Grant: "page:map"}},
	}
	apps, err := application.New([]string{"library"}, application.Plugin{
		Entry: application.Entry{ID: "library", API: 1}, Pages: []application.Page{{ID: "books", Title: "Books", Permission: "catalog:read"}},
		Mount: func() (func() error, error) { return nil, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	rights := grants{"page:books": true, "page:map": true, "catalog:read": true}
	a, err := rbac.New(rights)
	if err != nil {
		t.Fatal(err)
	}
	for _, allowed := range []bool{true, false} {
		rights["catalog:read"] = allowed
		session, err := Project(t.Context(), p, a, apps, source, nil)
		if err != nil {
			t.Fatal(err)
		}
		menu, err := VisiblePages(t.Context(), p, a, source)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(menu, session.Pages) || len(menu[application.StandalonePages]) != 1 || len(menu["library"]) > 1 || (len(menu["library"]) == 1) != allowed {
			t.Fatal(menu, session)
		}
	}
	rights["page:books"] = false
	rights["catalog:read"] = true
	menu, err := VisiblePages(t.Context(), p, a, source)
	if err != nil || len(menu["library"]) != 0 || len(source["library"]) != 2 {
		t.Fatal(menu, err)
	}
	static, err := Project(t.Context(), p, a, apps, nil, nil)
	if err != nil || len(static.Pages["library"]) != 1 {
		t.Fatal(static, err)
	}
	machine := principal(t, apikey.Provider)
	session, err := Project(t.Context(), machine, a, apps, source, []string{"catalog:read"})
	if err != nil || len(session.Pages) != 0 || len(session.Applications) != 0 || len(session.Permissions) != 1 {
		t.Fatal(session, err)
	}
	if _, err = Project(t.Context(), auth.Principal{}, a, apps, source, nil); !errors.Is(err, rbac.ErrUnauthenticated) {
		t.Fatal(err)
	}
}
