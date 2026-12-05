package grid

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/controller"
	"github.com/gomnium/gomnium/grid/internal/testing/models"
	"github.com/gomnium/gomnium/orm"
)

type writePolicy struct {
	calls int
	deny  Access
}

func (p *writePolicy) Allow(_ context.Context, _ auth.Principal, a Access) (bool, error) {
	return a != p.deny, nil
}
func (p *writePolicy) AllowMany(ctx context.Context, actor auth.Principal, a []Access) ([]bool, error) {
	p.calls++
	out := make([]bool, len(a))
	for i := range a {
		out[i], _ = p.Allow(ctx, actor, a[i])
	}
	return out, nil
}

func TestPrepareWriteSnapshot(t *testing.T) {
	p := &writePolicy{}
	c, src := config(), base()
	c.Policy, c.WriteFields = p, []string{"name", "status", "salary"}
	src.d.Fields[1].Required = true
	src.d.Fields[3].Min = "0"
	g := newGrid(t, c, src)
	for _, body := range []string{`null`, `{}`, `{"internal":"private"}`, `{"id":1}`, `{"status":"active"}`, `{"name":" "}`, `{"name":null}`, `{"name":"Anna","salary":-1}`, `{"name":"Anna","status":"A"}`} {
		if _, err := g.PrepareWrite(ctx, actor, CreatePermission, json.RawMessage(body)); !errors.Is(err, ErrInput) {
			t.Fatalf("%s: %v", body, err)
		}
	}
	before := p.calls
	body := map[string]any{"name": "Anna", "salary": 42, "status": "active"}
	write, err := g.PrepareWrite(ctx, actor, UpdatePermission, body)
	if err != nil || p.calls != before+1 {
		t.Fatalf("expected one authorization per write: %d %v", p.calls-before, err)
	}
	if err := write.Validate(ctx, nil, nil); err != nil {
		t.Fatal(err)
	}
	p.deny = Access{GridID: c.ID, Field: "salary", Operation: UpdatePermission}
	if _, err := g.PrepareWrite(ctx, actor, UpdatePermission, body); !errors.Is(err, ErrDenied) || p.calls != before+2 {
		t.Fatal("revoked grant ignored", err)
	}
	p.deny = Access{GridID: c.ID, Operation: Read}
	if _, err := g.PrepareWrite(ctx, actor, UpdatePermission, body); !errors.Is(err, ErrDenied) {
		t.Fatal("resource ignored", err)
	}
	for _, op := range []Operation{ActionPermission, Read} {
		if _, err := g.PrepareWrite(ctx, actor, op, body); !errors.Is(err, ErrConfiguration) {
			t.Fatal(err)
		}
	}
	g = newGrid(t, config(), base())
	if _, err := g.PrepareWrite(ctx, actor, UpdatePermission, body); !errors.Is(err, ErrConfiguration) {
		t.Fatal("write without opt-in", err)
	}
}

func writeFixture(t *testing.T, target *Grid) (Config, *source) {
	t.Helper()
	src := relationSource()
	src.d.Fields = append(src.d.Fields, Field{ID: "dept_id", Type: Integer, Nullable: true})
	b := binding(t)
	c := Config{ID: "staff", Policy: PolicyFunc(allPolicy),
		WriteFields:    []string{"name", "department", "skills"},
		RequiredInputs: []string{"department", "skills"},
		Relations: []RelationOptions{
			{Field: "department", Target: target, ValueField: "id", LabelField: "name", Binding: b, Route: "employees.edit", Assignment: &RelationAssignment{Input: "dept_id", Create: true, Update: true}},
			{Field: "skills", Target: target, ValueField: "id", LabelField: "name", Binding: b, Route: "employees.edit", Assignment: &RelationAssignment{Input: "skill_ids", Update: true}},
		},
	}
	return c, src
}

func TestAssignmentRulesAndAliases(t *testing.T) {
	target := newGrid(t, config(), base())
	c, src := writeFixture(t, target)
	g := newGrid(t, c, src)
	c.Relations[0].Assignment.Input = "untrusted"
	g.SetRequirementResolver(func(context.Context, auth.Principal, string, []ReviewField) (map[string]Requirement, error) {
		return map[string]Requirement{"department": {Update: true}, "skills": {Update: true}}, nil
	})
	for _, body := range []string{`{"skill_ids":null}`, `{"skill_ids":[1,1]}`, `{"skill_ids":["1"]}`, `{"skill_ids":[null]}`, `{"dept_id":{}}`, `{"dept_id":"1"}`} {
		if _, err := g.PrepareWrite(ctx, actor, UpdatePermission, json.RawMessage(body)); !errors.Is(err, ErrAssignment) {
			t.Fatalf("%s: %v", body, err)
		}
	}
	if _, err := g.PrepareWrite(ctx, actor, CreatePermission, map[string]any{"skill_ids": []int{1}}); !errors.Is(err, ErrDenied) {
		t.Fatal("update-only assignment accepted on create", err)
	}
	current := map[string]any{"dept_id": 7, "skills": []int{10}}
	for _, tc := range []struct {
		body    string
		missing string
	}{
		{`{"name":"Mira"}`, ""},
		{`{"dept_id":null}`, "department"},
		{`{"skill_ids":[]}`, "skills"},
	} {
		write, err := g.PrepareWrite(ctx, actor, UpdatePermission, json.RawMessage(tc.body))
		if err != nil {
			t.Fatal(err)
		}
		if write.NeedsCurrent("skills") != (tc.missing != "skills") || write.NeedsCurrent("department") != (tc.missing != "department") {
			t.Fatal("incorrect missing-value plan")
		}
		err = write.Validate(ctx, current, nil)
		var missing *RequiredFieldError
		if tc.missing == "" && err != nil || tc.missing != "" && (!errors.As(err, &missing) || missing.Field != tc.missing) {
			t.Fatalf("%s: %v", tc.body, err)
		}
	}
	if current["dept_id"] != 7 || current["department"] != nil {
		t.Fatal("existing values mutated")
	}
}

func TestAssignmentSchemaAndDirectWriteAgree(t *testing.T) {
	parentPolicy, targetPolicy := &writePolicy{}, &writePolicy{}
	target := newGrid(t, Config{ID: "teams", Policy: targetPolicy}, base())
	c, src := writeFixture(t, target)
	c.Policy = parentPolicy
	g := newGrid(t, c, src)
	body := map[string]any{"dept_id": 1, "name": "A", "skill_ids": []int{1, 2}}
	if _, err := g.PrepareWrite(ctx, actor, UpdatePermission, body); err != nil || parentPolicy.calls != 1 || targetPolicy.calls != 1 {
		t.Fatal(err, parentPolicy.calls, targetPolicy.calls)
	}
	for _, denied := range []Access{
		{GridID: "staff", Operation: UpdatePermission, Field: "department"},
		{GridID: "staff", Operation: UpdatePermission, Field: "dept_id"},
		{GridID: "staff", Operation: Read, Field: "dept_id"},
		{GridID: "staff", Operation: OptionsPermission, Field: "department"},
		{GridID: "teams", Operation: Read},
		{GridID: "teams", Operation: Read, Field: "id"},
		{GridID: "teams", Operation: Read, Field: "name"},
	} {
		parentPolicy.deny, targetPolicy.deny = denied, denied
		s, err := g.SchemaForView(ctx, actor, Update)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range s.Fields {
			if f.ID == "dept_id" && f.Views.Update || f.ID == "department" && f.Relation.Assignment != nil && f.Relation.Assignment.Update {
				t.Fatal("denied assignment published", denied, f.ID)
			}
		}
		if _, err := g.PrepareWrite(ctx, actor, UpdatePermission, map[string]any{"dept_id": 1}); !errors.Is(err, ErrDenied) {
			t.Fatal("denied assignment accepted", denied, err)
		}
		if err := g.AuthorizeField(ctx, actor, "dept_id", UpdatePermission); !errors.Is(err, ErrDenied) {
			t.Fatal("raw FK bypass", denied, err)
		}
	}
}

func TestAssignmentChecksBorrowTransactionAndPreserveTargetScope(t *testing.T) {
	client, mock := ormFixture(t)
	targetSource, err := Orm[models.Department](client, OrmOptions[models.Department]{Scope: func(context.Context, auth.Principal) ([]orm.Condition, error) {
		return []orm.Condition{orm.Ne("Name", "private")}, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	target := newGrid(t, config(), targetSource)
	c, src := writeFixture(t, target)
	g := newGrid(t, c, src)
	write, err := g.PrepareWrite(ctx, actor, UpdatePermission, map[string]any{"dept_id": 7})
	if err != nil {
		t.Fatal(err)
	}
	if err := write.Validate(ctx, nil, struct{}{}); !errors.Is(err, ErrConfiguration) {
		t.Fatal(err)
	}
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT COUNT.*name.*id`).WithArgs("private", 7).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectRollback()
	err = client.WithTx(ctx, nil, func(tx *models.Client) error { return write.Validate(ctx, nil, tx) })
	if !errors.Is(err, ErrAssignment) {
		t.Fatal("scoped target missing", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestWriteConfiguration(t *testing.T) {
	target := newGrid(t, config(), base())
	for _, change := range []func(*Config){
		func(c *Config) { c.WriteFields = append(c.WriteFields, "id") },
		func(c *Config) { c.WriteFields = append(c.WriteFields, "unknown") },
		func(c *Config) { c.WriteFields = append(c.WriteFields, "dept_id") },
		func(c *Config) { c.WriteFields = append(c.WriteFields, "reports") },
		func(c *Config) { c.WriteFields = []string{"name"} },
		func(c *Config) { c.Relations[1].Assignment.Input = "dept_id" },
		func(c *Config) { c.Relations[0].Assignment.Input = "id" },
	} {
		c, src := writeFixture(t, target)
		change(&c)
		if _, err := New(c, src); !errors.Is(err, ErrConfiguration) {
			t.Fatal(err)
		}
	}
}

func TestWriteScalarValidation(t *testing.T) {
	for _, tc := range []struct {
		f     Field
		value string
		valid bool
	}{
		{Field{Type: Decimal, Min: "0", Max: "100", Precision: 5, Scale: 2}, `"0.00"`, true},
		{Field{Type: Decimal, Max: "100"}, `"101"`, false},
		{Field{Type: Decimal, Precision: 5, Scale: 2}, `"1.001"`, false},
		{Field{Type: String, Pattern: "^a"}, `"b"`, false},
		{Field{Type: LongText}, string(raw(strings.Repeat("x", MaxText+1))), true},
		{Field{Type: Date}, `"2024-02-30"`, false},
		{Field{Type: Set, Values: []string{"a", "b"}}, `["b","a"]`, true},
		{Field{Type: Set, Values: []string{"a", "b"}}, `["a","a"]`, false},
		{Field{Type: Set, Values: []string{"a", "b"}, Required: true}, `[]`, false},
	} {
		if validInput(tc.f, json.RawMessage(tc.value)) != tc.valid {
			t.Fatal(tc.f.Type, tc.value)
		}
	}
	for _, err := range []error{ErrInput, ErrAssignment, &RequiredFieldError{"name"}} {
		var httpErr *controller.HTTPError
		if !errors.As(HTTPError(err), &httpErr) || httpErr.Status != 422 || !slices.Contains([]string{"invalid_fields", "invalid_relation", "required_field"}, httpErr.Code) {
			t.Fatal(err)
		}
	}
}
