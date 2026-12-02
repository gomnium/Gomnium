package models

import (
	"context"
	"errors"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gomnium/gomnium/orm"
	ent "github.com/gomnium/gomnium/orm/internal/testing/models/ent"
	"testing"
)

func client(t *testing.T) (*Client, sqlmock.Sqlmock) {
	t.Helper()
	db, m, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewClient(db, "postgres", nil); err == nil {
		t.Fatal("nil Ent option accepted")
	}
	c, err := NewClient(db, "postgres")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := m.ExpectationsWereMet(); err != nil {
			t.Error(err)
		}
		_ = db.Close()
	})
	return c, m
}
func TestFacadeSnapshotsAndValidation(t *testing.T) {
	c, _ := client(t)
	m := UserFromEnt(&ent.User{ID: 1, Name: "Loaded", Age: 4, Active: true}, orm.Options{Fields: []string{"Name"}})
	if !m.Loaded("ID") || !m.Loaded("Name") || m.Loaded("Age") || m.Age != 0 {
		t.Fatal(m)
	}
	m.Age = 99
	if err := m.Update(t.Context(), c); err != nil {
		t.Fatal(err)
	} // No changed loaded fields: no SQL.
	m.ID = 2
	if err := m.Update(t.Context(), c); !errors.Is(err, orm.ErrPrimaryKey) {
		t.Fatal(err)
	}
	m = &User{ID: 1}
	if err := m.Update(t.Context(), c); !errors.Is(err, orm.ErrUnloaded) {
		t.Fatal(err)
	}
	m = UserFromEnt(&ent.User{ID: 1, Name: "Loaded", Code: "fixed"}, orm.Options{})
	m.Code = "changed"
	if err := m.Update(t.Context(), c); !errors.Is(err, orm.ErrImmutable) {
		t.Fatal(err)
	}
	for _, f := range []func() error{func() error { return (&User{Name: ""}).Create(t.Context(), c) }, func() error { return m.Update(t.Context(), c, "bad") }, func() error { return (&User{Orders: []*Order{{}}}).Create(t.Context(), c) }, func() error { return m.AddOrders(t.Context(), c, -1) }, func() error { return m.SetAddress(t.Context(), c, -1) }} {
		if err := f(); err == nil {
			t.Fatal("invalid input accepted")
		}
	}
	if _, err := NewClient(nil, "postgres"); err == nil {
		t.Fatal("nil pool")
	}
	var nilModel *User
	for _, err := range []error{nilModel.Create(t.Context(), c), nilModel.Update(t.Context(), c), nilModel.Delete(t.Context(), c), nilModel.First(t.Context(), c), nilModel.Purge(t.Context(), c)} {
		if err == nil {
			t.Fatal("nil receiver")
		}
	}
	for _, q := range []*orm.Selection[User]{c.QueryUser().Select("bad"), c.QueryUser().OrderBy(orm.Asc("bad")), c.QueryUser().With(orm.With("bad")), c.QueryUser().Select("Name").With(orm.With("Orders")), c.QueryUser().Where(orm.Has("Orders", orm.Eq("bad", 1))), c.QueryUser().With(orm.With("Roles").Where(orm.Eq("bad", 1))), c.QueryUser().With(orm.With("Roles"), orm.With("Roles"))} {
		if _, err := q.All(t.Context()); err == nil {
			t.Fatal("invalid query accepted")
		}
	}
}
func TestNativeCreateAndEmptyQueries(t *testing.T) {
	c, m := client(t)
	m.ExpectQuery(`INSERT INTO "public"."orm_users"`).WithArgs("New", "new@example.test", true, 0, "fixed").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(10))
	u := User{Name: "New", Email: "new@example.test", Code: "fixed"}
	if err := u.Create(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	if u.ID != 10 || !u.Active || !u.Loaded("Age") {
		t.Fatal(u)
	}
	m.ExpectQuery(`SELECT .+ FROM "public"."orm_users"`).WillReturnRows(sqlmock.NewRows([]string{"id", "name", "email_address", "active", "age", "code", "nickname", "deleted_at"}))
	if err := u.First(t.Context(), c, orm.Eq("ID", 11)); !errors.Is(err, orm.ErrNotFound) {
		t.Fatal(err)
	}
	if u.ID != 10 {
		t.Fatal("failed load mutated model")
	}
	m.ExpectQuery(`SELECT COUNT`).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	if n, err := c.QueryUser().Count(t.Context()); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}
func TestTransactionDelegation(t *testing.T) {
	c, m := client(t)
	abort := errors.New("abort")
	m.ExpectBegin()
	m.ExpectRollback()
	if err := c.WithTx(t.Context(), nil, func(tx *Client) error { return abort }); !errors.Is(err, abort) {
		t.Fatal(err)
	}
	m.ExpectBegin()
	m.ExpectCommit()
	if err := c.WithTx(t.Context(), nil, func(tx *Client) error { return nil }); err != nil {
		t.Fatal(err)
	}
	m.ExpectBegin()
	m.ExpectRollback()
	func() {
		defer func() {
			if recover() == nil {
				t.Error("panic swallowed")
			}
		}()
		_ = c.WithTx(t.Context(), nil, func(*Client) error { panic("callback") })
	}()
	m.ExpectBegin().WillReturnError(context.Canceled)
	if _, err := c.Begin(t.Context(), nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := c.WithTx(t.Context(), nil, nil); err != orm.ErrConfiguration {
		t.Fatal(err)
	}
}

func TestNilFacadeBoundaries(t *testing.T) {
	valid, _ := client(t)
	cases := []struct {
		name   string
		model  *User
		client *Client
	}{
		{"model", nil, valid}, {"client", &User{ID: 1}, nil}, {"native", &User{ID: 1}, &Client{}}, {"native graph", &User{ID: 1}, &Client{Client: &ent.Client{}}},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			for name, run := range map[string]func() error{
				"First":   func() error { return tt.model.First(t.Context(), tt.client) },
				"Create":  func() error { return tt.model.Create(t.Context(), tt.client) },
				"Update":  func() error { return tt.model.Update(t.Context(), tt.client, "Name") },
				"Delete":  func() error { return tt.model.Delete(t.Context(), tt.client) },
				"Purge":   func() error { return tt.model.Purge(t.Context(), tt.client) },
				"Add":     func() error { return tt.model.AddOrders(t.Context(), tt.client, 1) },
				"Remove":  func() error { return tt.model.RemoveRoles(t.Context(), tt.client, 1) },
				"Replace": func() error { return tt.model.ReplaceOrders(t.Context(), tt.client) },
				"Set":     func() error { return tt.model.SetAddress(t.Context(), tt.client, -1) },
				"Graph": func() error {
					return tt.model.CreateGraph(t.Context(), tt.client, func(*Client, *User) error { t.Fatal("invalid graph callback executed"); return nil })
				},
			} {
				if err := run(); !errors.Is(err, orm.ErrConfiguration) {
					t.Errorf("%s: %v", name, err)
				}
			}
			if tt.model.ORMQuery(tt.client) != nil {
				t.Error("invalid query factory accepted")
			}
			if tt.client == nil || !tt.client.valid() {
				if _, err := tt.client.QueryUser().All(t.Context()); !errors.Is(err, orm.ErrConfiguration) {
					t.Error(err)
				}
				if _, err := tt.client.QueryUser().Count(t.Context()); !errors.Is(err, orm.ErrConfiguration) {
					t.Error(err)
				}
				if _, err := tt.client.Begin(t.Context(), nil); !errors.Is(err, orm.ErrConfiguration) {
					t.Error(err)
				}
				if err := tt.client.WithTx(t.Context(), nil, func(*Client) error { t.Fatal("invalid transaction callback executed"); return nil }); !errors.Is(err, orm.ErrConfiguration) {
					t.Error(err)
				}
				if err := tt.client.Close(); !errors.Is(err, orm.ErrConfiguration) {
					t.Error(err)
				}
			}
		})
	}
	for _, tx := range []*Tx{nil, {}} {
		if tx.Client() != nil {
			t.Fatal("invalid transaction exposed a client")
		}
		if err := tx.Commit(); !errors.Is(err, orm.ErrConfiguration) {
			t.Fatal(err)
		}
		if err := tx.Rollback(); !errors.Is(err, orm.ErrConfiguration) {
			t.Fatal(err)
		}
		if err := (&User{}).First(t.Context(), tx.Client()); !errors.Is(err, orm.ErrConfiguration) {
			t.Fatal(err)
		}
	}
	if err := UserQueryOptions(nil, orm.Options{}, 0, false); err != orm.ErrConfiguration {
		t.Fatal(err)
	}
	if err := (&User{}).CreateGraph(t.Context(), valid, nil); err != orm.ErrConfiguration {
		t.Fatal(err)
	}
}

func TestCreateGraphFailureDoesNotPublishParent(t *testing.T) {
	c, m := client(t)
	u := User{Name: "Parent", Email: "parent@example.test", Code: "fixed"}
	abort := errors.New("child failed")
	for _, panicCallback := range []bool{false, true} {
		m.ExpectBegin()
		m.ExpectQuery(`INSERT INTO "public"."orm_users"`).WithArgs("Parent", "parent@example.test", true, 0, "fixed").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(71))
		m.ExpectRollback()
		func() {
			defer func() {
				got := recover()
				if panicCallback && got != "child panic" {
					t.Errorf("unexpected panic %v", got)
				}
			}()
			err := u.CreateGraph(t.Context(), c, func(tx *Client, parent *User) error {
				if parent.ID != 71 || tx == c {
					t.Fatal("graph did not receive transactional parent")
				}
				if panicCallback {
					panic("child panic")
				}
				return abort
			})
			if panicCallback {
				t.Error("panic suppressed")
			}
			if !errors.Is(err, abort) {
				t.Error(err)
			}
		}()
		if u.ID != 0 || u.HasSnapshot() {
			t.Fatal("failed graph published parent", u)
		}
	}
	m.ExpectBegin()
	m.ExpectRollback()
	if err := (&User{Orders: []*Order{{}}}).CreateGraph(t.Context(), c, func(*Client, *User) error { t.Fatal("graph ignored invalid parent"); return nil }); !errors.Is(err, orm.ErrRelation) {
		t.Fatal(err)
	}
}

func TestCreateGraphRefreshAndCommitPublication(t *testing.T) {
	for _, scenario := range []string{"success", "refresh error", "missing parent", "commit error"} {
		t.Run(scenario, func(t *testing.T) {
			c, m := client(t)
			user := User{Name: "Created", Email: "graph-unit@example.test", Age: 8, Code: "fixed"}
			original := user
			m.ExpectBegin()
			m.ExpectQuery(`INSERT INTO "public"."orm_users"`).WithArgs("Created", "graph-unit@example.test", true, 8, "fixed").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(71))
			query := m.ExpectQuery(`SELECT .+ FROM "public"."orm_users" WHERE .*"id" = \$1`).WithArgs(71)
			failure := errors.New(scenario)
			columns := []string{"id", "name", "email_address", "active", "age", "code", "nickname", "deleted_at"}
			switch scenario {
			case "refresh error":
				query.WillReturnError(failure)
				m.ExpectRollback()
			case "missing parent":
				query.WillReturnRows(sqlmock.NewRows(columns))
				m.ExpectRollback()
			default:
				query.WillReturnRows(sqlmock.NewRows(columns).AddRow(71, "Persisted", "graph-unit@example.test", false, 0, "fixed", nil, nil))
				commit := m.ExpectCommit()
				if scenario == "commit error" {
					commit.WillReturnError(failure)
				}
			}
			err := user.CreateGraph(t.Context(), c, func(tx *Client, parent *User) error {
				if parent.ID != 71 || user.ID != 0 {
					t.Fatal("parent published before transaction completion")
				}
				// The returned row controls publication, not this mutable callback view.
				parent.ID = 72
				parent.Name = "Unsaved callback"
				parent.Age = 99
				return nil
			})
			switch scenario {
			case "success":
				if err != nil || user.ID != 71 || user.Name != "Persisted" || user.Age != 0 || user.Active || !user.HasSnapshot() || user.Changed("Name", user.Name) {
					t.Fatal("parent did not use refreshed persisted state", err)
				}
			default:
				expected := failure
				if scenario == "missing parent" {
					expected = orm.ErrNotFound
				}
				if !errors.Is(err, expected) || user.ID != original.ID || user.Name != original.Name || user.Age != original.Age || user.HasSnapshot() {
					t.Fatal("failed refresh/commit published parent", err)
				}
			}
		})
	}
}
