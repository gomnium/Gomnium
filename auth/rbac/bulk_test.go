package rbac

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/gomnium/gomnium/auth"
	fixture "github.com/gomnium/gomnium/auth/internal/testing/rbacfixture"
)

type bulkStoreFunc struct {
	Store
	many func(context.Context, auth.Principal, []Check) ([]bool, error)
}

func (s bulkStoreFunc) CheckMany(c context.Context, p auth.Principal, r []Check) ([]bool, error) {
	return s.many(c, p, r)
}
func TestBulkEquivalenceAndFreshness(t *testing.T) {
	p, _, _ := fixture.Principal(t)
	checks := []Check{{All, []string{"employees:read", "employees.name:read"}}, {Any, []string{"employees.salary:read", "employees.name:read"}}, {All, []string{"employees.salary:read"}}, {All, nil}, {Any, nil}}
	grants := []Permission{{Key: "employees:read"}, {Key: "employees.name:read"}}
	calls := 0
	store := bulkStoreFunc{many: func(_ context.Context, got auth.Principal, r []Check) ([]bool, error) {
		if got.User() != p.User() {
			t.Fatal("principal changed")
		}
		calls++
		return Decide(r, grants)
	}}
	a, _ := New(store)
	for i := 0; i < 2; i++ {
		got, e := a.CheckMany(t.Context(), p, checks)
		if e != nil {
			t.Fatal(e)
		}
		for j, c := range checks {
			if got[j] != Allows(c.Match, c.Keys, grants) {
				t.Fatal(c, got)
			}
		}
		grants = nil
	}
	if calls != 2 {
		t.Fatal(calls)
	}
	// Fallback remains equivalent for existing stores; empty checks do no I/O.
	individualCalls := 0
	old, _ := New(storeFunc(func(_ context.Context, _ auth.Principal, m Match, k []string) (bool, error) {
		individualCalls++
		return Allows(m, k, []Permission{{Key: "employees.name:read"}}), nil
	}))
	got, e := old.CheckMany(t.Context(), p, checks)
	if e != nil || !reflect.DeepEqual(got, []bool{false, true, false, false, false}) || individualCalls != 3 {
		t.Fatal(got, e, individualCalls)
	}
}
func TestBulkValidationFailClosedAndOwnership(t *testing.T) {
	p, _, _ := fixture.Principal(t)
	invalid := [][]Check{{{Match: Match(99)}}, {{Keys: []string{"bad"}}}, make([]Check, MaxChecks+1)}
	manyKeys := make([]Check, 300)
	for i := range manyKeys {
		manyKeys[i] = Check{Keys: make([]string, 64)}
		for j := range manyKeys[i].Keys {
			manyKeys[i].Keys[j] = "a:b"
		}
	}
	invalid = append(invalid, manyKeys)
	a, _ := New(bulkStoreFunc{many: func(context.Context, auth.Principal, []Check) ([]bool, error) {
		t.Fatal("invalid request reached store")
		return nil, nil
	}})
	for _, c := range invalid {
		if out, e := a.CheckMany(t.Context(), p, c); e == nil || out != nil {
			t.Fatal(e)
		}
	}
	if out, e := a.CheckMany(t.Context(), auth.Principal{}, nil); !errors.Is(e, ErrUnauthenticated) || out != nil {
		t.Fatal(out, e)
	}
	var zero *Authorizer
	if _, e := zero.CheckMany(t.Context(), p, nil); !errors.Is(e, ErrConfiguration) {
		t.Fatal(e)
	}
	out, e := a.CheckMany(t.Context(), p, nil)
	if e != nil || len(out) != 0 {
		t.Fatal(out, e)
	}
	for _, response := range []struct {
		out []bool
		err error
	}{{nil, nil}, {[]bool{true}, ErrUnavailable}} {
		bad, _ := New(bulkStoreFunc{many: func(context.Context, auth.Principal, []Check) ([]bool, error) { return response.out, response.err }})
		out, e := bad.CheckMany(t.Context(), p, []Check{{Keys: []string{"a:b"}}})
		if out != nil || e == nil {
			t.Fatal(out, e)
		}
	}
	checks := []Check{{Keys: []string{"a:b"}}, {}}
	backing := []bool{true, true}
	owned, _ := New(bulkStoreFunc{many: func(_ context.Context, _ auth.Principal, c []Check) ([]bool, error) {
		c[0].Keys[0] = "changed:key"
		return backing, nil
	}})
	out, e = owned.CheckMany(t.Context(), p, checks)
	if e != nil || checks[0].Keys[0] != "a:b" || out[1] {
		t.Fatal(out, e, checks)
	}
	out[0] = false
	if !backing[0] {
		t.Fatal("result aliases store")
	}
	if _, e = Decide([]Check{{Keys: []string{"bad"}}}, nil); !errors.Is(e, ErrInvalid) {
		t.Fatal(e)
	}
	if _, e = Decide([]Check{{Keys: []string{"a:b"}}}, []Permission{{Key: "BAD"}}); !errors.Is(e, ErrIntegrity) {
		t.Fatal(e)
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e = a.CheckMany(canceled, p, checks); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	fallback, _ := New(storeFunc(func(context.Context, auth.Principal, Match, []string) (bool, error) { return true, ErrUnavailable }))
	if out, e = fallback.CheckMany(t.Context(), p, checks); out != nil || !errors.Is(e, ErrUnavailable) {
		t.Fatal(out, e)
	}
	cancelAfter, cancel := context.WithCancel(t.Context())
	late, _ := New(bulkStoreFunc{many: func(context.Context, auth.Principal, []Check) ([]bool, error) {
		cancel()
		return []bool{true, true}, nil
	}})
	if out, e = late.CheckMany(cancelAfter, p, checks); out != nil || !errors.Is(e, context.Canceled) {
		t.Fatal(out, e)
	}
}
