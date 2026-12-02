package rbac

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/gomnium/gomnium/auth"
	fixture "github.com/gomnium/gomnium/auth/internal/testing/rbacfixture"
)

type storeFunc func(context.Context, auth.Principal, Match, []string) (bool, error)

func (s storeFunc) Check(c context.Context, p auth.Principal, m Match, k []string) (bool, error) {
	return s(c, p, m, k)
}
func TestAuthorizationBoundary(t *testing.T) {
	p, _, _ := fixture.Principal(t)
	for _, store := range []Store{nil, storeFunc(nil)} {
		if _, e := New(store); !errors.Is(e, ErrConfiguration) {
			t.Fatal(e)
		}
	}
	s := storeFunc(func(_ context.Context, got auth.Principal, m Match, k []string) (bool, error) {
		if got.User() != p.User() {
			t.Fatal("principal changed")
		}
		return Allows(m, k, []Permission{{Key: "shipments:read"}}), nil
	})
	a, e := New(s)
	if e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct {
		m    Match
		k    []string
		want bool
	}{
		{All, []string{"shipments:read"}, true}, {All, []string{"shipments:read", "shipments:delete"}, false}, {Any, []string{"shipments:delete", "shipments:read"}, true}, {Any, []string{"unknown:read"}, false}, {All, nil, false}, {Any, nil, false},
	} {
		var got bool
		var e error
		if tc.m == All {
			got, e = a.CheckAll(t.Context(), p, tc.k...)
		} else {
			got, e = a.CheckAny(t.Context(), p, tc.k...)
		}
		if e != nil || got != tc.want {
			t.Fatal(tc, got, e)
		}
	}
	if yes, e := a.Check(t.Context(), p, "shipments:read"); !yes || e != nil {
		t.Fatal(yes, e)
	}
	if yes, e := a.Check(t.Context(), auth.Principal{}, "shipments:read"); yes || !errors.Is(e, ErrUnauthenticated) {
		t.Fatal(yes, e)
	}
	var zero *Authorizer
	for _, bad := range []*Authorizer{zero, {}, {store: storeFunc(nil)}} {
		if yes, e := bad.Check(t.Context(), p, "shipments:read"); yes || !errors.Is(e, ErrConfiguration) {
			t.Fatal(yes, e)
		}
	}
	if yes, e := a.Check(t.Context(), p, "INVALID"); yes || !errors.Is(e, ErrInvalid) {
		t.Fatal(yes, e)
	}
	unavailable := errors.New("operational")
	broken, _ := New(storeFunc(func(context.Context, auth.Principal, Match, []string) (bool, error) { return true, unavailable }))
	if yes, e := broken.Check(t.Context(), p, "shipments:read"); yes || !errors.Is(e, unavailable) {
		t.Fatal("error allowed", yes, e)
	}
}
func TestKeysAndMatch(t *testing.T) {
	for _, key := range []string{"a", "shipping-operator", "a.b_c-9", strings.Repeat("a", 64)} {
		if e := ValidateRoleKey(key); e != nil {
			t.Fatal(key, e)
		}
	}
	for _, key := range []string{"", "Admin", "9role", "a:b", " a", "a ", "a\n", "ä", strings.Repeat("a", 65), "*"} {
		if e := ValidateRoleKey(key); !errors.Is(e, ErrInvalid) {
			t.Fatal(key, e)
		}
	}
	for _, key := range []string{"users:read", "shipments:delete", "a.b:x-y", "a:b_c"} {
		if e := ValidatePermission(key); e != nil {
			t.Fatal(key, e)
		}
	}
	for _, key := range []string{"read", ":read", "users:", "users:read:all", "users:*", "Users:read"} {
		if e := ValidatePermission(key); !errors.Is(e, ErrInvalid) {
			t.Fatal(key, e)
		}
	}
	if ValidateRequest(Match(99), nil) == nil || ValidateRequest(All, make([]string, 65)) == nil {
		t.Fatal("unbounded/invalid match")
	}
	if Allows(All, nil, nil) || Allows(Any, nil, nil) || Allows(Match(99), []string{"a:b"}, nil) {
		t.Fatal("default allow")
	}
	if !Allows(All, []string{"a:b", "a:b"}, []Permission{{Key: "a:b"}}) || Allows(Any, []string{"a:c"}, []Permission{{Key: "a:b"}}) {
		t.Fatal("exact union")
	}
	for _, r := range []RoleInput{{Key: "a", Name: "A"}, {Key: "a", Name: strings.Repeat("a", 256), Description: strings.Repeat("a", 2048)}} {
		if r.Validate() != nil {
			t.Fatal(r)
		}
	}
	for _, r := range []RoleInput{{}, {Key: "A", Name: "A"}, {Key: "a"}, {Key: "a", Name: "a\n"}, {Key: "a", Name: strings.Repeat("a", 257)}, {Key: "a", Name: "a", Description: strings.Repeat("a", 2049)}, {Key: "a", Name: "a", Description: "a\x00"}} {
		if r.Validate() == nil {
			t.Fatal(r)
		}
	}
	for _, d := range []string{strings.Repeat("a", 2049), "x\r", "x\n", "x\x00", "\xff"} {
		if ValidateDescription(d) == nil {
			t.Fatal(d)
		}
	}
	if ValidateDescription("") != nil {
		t.Fatal("empty optional description")
	}
}

func TestResourceAndFieldKeysComposeWithoutImplicitGrants(t *testing.T) {
	p, _, _ := fixture.Principal(t)
	for _, key := range []string{"employees:read", "employees.salary:read", "employees.salary:create", "employees.salary:update"} {
		if err := ValidatePermission(key); err != nil {
			t.Fatal(key, err)
		}
	}
	for _, tc := range []struct {
		name             string
		grants, required []string
		want             bool
	}{
		{name: "resource alone does not grant field", grants: []string{"employees:read"}, required: []string{"employees:read", "employees.salary:read"}},
		{name: "field alone does not cross resource boundary", grants: []string{"employees.salary:read"}, required: []string{"employees:read", "employees.salary:read"}},
		{name: "both grant read", grants: []string{"employees:read", "employees.salary:read"}, required: []string{"employees:read", "employees.salary:read"}, want: true},
		{name: "read never implies update", grants: []string{"employees:read", "employees.salary:read"}, required: []string{"employees:update", "employees.salary:update"}},
		{name: "update never implies read", grants: []string{"employees:update", "employees.salary:update"}, required: []string{"employees:read", "employees.salary:read"}},
		{name: "write without read can be explicit", grants: []string{"employees:update", "employees.salary:update"}, required: []string{"employees:update", "employees.salary:update"}, want: true},
		{name: "update never implies create", grants: []string{"employees:update", "employees.salary:update"}, required: []string{"employees:create", "employees.salary:create"}},
		{name: "new field defaults deny", grants: []string{"employees:read", "employees.salary:read"}, required: []string{"employees:read", "employees.bonus:read"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			grants := make([]Permission, 0, len(tc.grants))
			for _, key := range tc.grants {
				grants = append(grants, Permission{Key: key})
			}
			a, err := New(storeFunc(func(_ context.Context, _ auth.Principal, m Match, keys []string) (bool, error) {
				return Allows(m, keys, grants), nil
			}))
			if err != nil {
				t.Fatal(err)
			}
			yes, err := a.CheckAll(t.Context(), p, tc.required...)
			if err != nil || yes != tc.want {
				t.Fatal(yes, err)
			}
		})
	}
}
