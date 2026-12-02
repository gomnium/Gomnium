package orm

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/rbac"
	"github.com/google/uuid"
)

func TestBulkOneTransactionAndInheritedUnion(t *testing.T) {
	s, m, p := testStore(t)
	checks := make([]rbac.Check, 300)
	for i := range checks {
		checks[i] = rbac.Check{Match: rbac.All, Keys: []string{"employees:read", fmt.Sprintf("employees.f%d:read", i)}}
	}
	m.ExpectBegin()
	script := append(authenticated(uuid.Nil), policyRow(false, management), assignments(roleID, parentID), roleRows(rrow(roleID, "child", parentID.String()), rrow(parentID, "parent", adminRole.String()), rrow(adminRole, "ancestor", nil)), permissions("employees:read", "employees.f0:read", "employees.f299:read"))
	expect(m, script, -1)
	m.ExpectCommit()
	got, e := s.CheckMany(t.Context(), p, checks)
	must(t, e)
	if len(got) != 300 || !got[0] || !got[299] || got[1] {
		t.Fatal(got)
	}
	// Exactly one Begin/continuity/policy/grant read/Commit was scripted for 300
	// decisions. A second transaction or N per-field load fails this test.
}
func TestBulkRevalidatesActorAndStoreFailures(t *testing.T) {
	checks := []rbac.Check{{Keys: []string{"a:b"}}, {Match: rbac.Any, Keys: []string{"a:b", "c:d"}}}
	for _, kind := range []string{"disabled", "stale", "deleted", "uninitialized", "revoked", "grant-error", "commit-error"} {
		t.Run(kind, func(t *testing.T) {
			s, m, p := testStore(t)
			m.ExpectBegin()
			script := authenticated(uuid.Nil)
			failAt := -1
			wantErr := error(nil)
			switch kind {
			case "disabled":
				script = []step{accounts(uuid.MustParse(account), uuid.Nil, "disabled")}
				wantErr = rbac.ErrUnauthenticated
			case "deleted":
				script = []step{accounts(uuid.Nil, uuid.Nil, "")}
				wantErr = rbac.ErrUnauthenticated
			case "stale":
				script[1] = rows(`SELECT EXISTS`, []string{"exists"}, []driver.Value{false})
				wantErr = rbac.ErrUnauthenticated
			case "uninitialized":
				script = append(script, policyRow(false, ""))
			default:
				script = append(script, policyRow(false, management), assignments(roleID), roleRows(rrow(roleID, "reader", nil)), permissions())
				if kind == "grant-error" {
					failAt = len(script) - 1
					wantErr = rbac.ErrUnavailable
				}
				if kind == "commit-error" {
					wantErr = rbac.ErrUnavailable
				}
			}
			expect(m, script, failAt)
			if kind == "commit-error" {
				m.ExpectCommit().WillReturnError(errors.New("private commit"))
			} else if wantErr != nil {
				m.ExpectRollback()
			} else {
				m.ExpectCommit()
			}
			out, e := s.CheckMany(t.Context(), p, checks)
			if wantErr != nil {
				want(t, e, wantErr)
				if out != nil {
					t.Fatal("partial decision escaped", out)
				}
			} else {
				must(t, e)
				if !reflect.DeepEqual(out, []bool{false, false}) {
					t.Fatal(out)
				}
			}
		})
	}
	s, _, p := testStore(t)
	if _, e := s.CheckMany(t.Context(), auth.Principal{}, checks); !errors.Is(e, rbac.ErrUnauthenticated) {
		t.Fatal(e)
	}
	if _, e := s.CheckMany(t.Context(), p, []rbac.Check{{Keys: []string{"bad"}}}); !errors.Is(e, rbac.ErrInvalid) {
		t.Fatal(e)
	}
	if out, e := s.CheckMany(t.Context(), p, nil); e != nil || len(out) != 0 {
		t.Fatal(out, e)
	}
	c, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e := s.CheckMany(c, p, checks); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}
