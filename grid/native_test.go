package grid

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/grid/internal/testing/models"
	"github.com/gomnium/gomnium/orm"
)

func TestNativeORMMetadataAndJSONQueries(t *testing.T) {
	client, mock := ormFixture(t)
	src, e := Orm[models.NativeEmployee](client)
	if e != nil {
		t.Fatal(e)
	}
	types := map[string]Type{"name": String, "description": LongText, "age": Integer, "salary": Decimal, "active": Boolean, "birth_date": Date, "work_start": Time, "created_at": DateTime, "status": Enum, "skills": Set, "public_id": UUID, "extra": JSON}
	c := Config{ID: "native_employees", Policy: PolicyFunc(allPolicy), Fields: []FieldOptions{{ID: "id", Views: &Views{}, Sortable: Bool(false)}}}
	g := newGrid(t, c, src)
	schema, e := g.Schema(ctx, actor)
	if e != nil {
		t.Fatal(e)
	}
	for id, typ := range types {
		f := schema.Fields[g.byID[id]]
		if f.Type != typ || f.LabelKey != "models.native_employee.fields."+id+".label" {
			t.Fatal(f)
		}
		if id == "birth_date" && !f.Nullable {
			t.Fatal(f)
		}
		if id == "salary" && (f.Precision != 12 || f.Scale != 2 || string(f.Default) != `"0.00"`) {
			t.Fatal(f)
		}
		if id == "status" && (len(f.Values) != 2 || len(f.Choices) != 2 || f.Choices[0].LabelKey != "employees.status.active") {
			t.Fatal(f)
		}
		if id == "skills" && (f.Sortable || !slices.Contains(f.FilterOperators, ContainsAll)) {
			t.Fatal(f)
		}
	}
	if _, ok := g.byID["password"]; ok {
		t.Fatal("credential discovered")
	}
	mock.ExpectQuery(`SELECT COUNT.*birth_date.*>=.*salary.*>=.*status.*IN.*skills.*@>`).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectQuery(`SELECT .*ORDER BY .*salary.*DESC.*id.*LIMIT 26`).WillReturnRows(sqlmock.NewRows([]string{"id", "name", "description", "age", "salary", "active", "birth_date", "work_start", "created_at", "status", "skills", "public_id", "extra", "department_id"}).AddRow(1, "Anna", "Biography", 30, "3000.12", true, time.Date(1990, 1, 2, 0, 0, 0, 0, time.FixedZone("civil", 7200)), "00:00:00.123456", time.Date(2024, 3, 31, 0, 30, 0, 0, time.UTC), "active", `["go","sql"]`, "a0000000-0000-4000-8000-000000000042", `{"big":12345678901234567890}`, nil))
	filters := &Expression{And: []Expression{*leaf("birth_date", Between, []string{"1980-01-01", "2000-01-01"}), *leaf("salary", GTE, "3000.00"), *leaf("status", In, []string{"active"}), *leaf("skills", ContainsAll, []string{"go", "sql"})}}
	page, e := g.Query(ctx, actor, Request{Filters: filters, Sort: []Sort{{Field: "salary", Direction: Desc}}})
	if e != nil {
		t.Fatal(e)
	}
	b, e := json.Marshal(page)
	if e != nil {
		t.Fatal(e)
	}
	text := string(b)
	for _, v := range []string{`"birth_date":"1990-01-02"`, `"salary":"3000.12"`, `"skills":["go","sql"]`, `12345678901234567890`, `"work_start":"00:00:00.123456"`, `"created_at":"2024-03-31T00:30:00Z"`} {
		if !strings.Contains(text, v) {
			t.Fatal(text, v)
		}
	}
	if strings.Contains(text, "password") {
		t.Fatal(text)
	}
	if e = mock.ExpectationsWereMet(); e != nil {
		t.Fatal(e)
	}
	// Native Ent validators run before any query, including direct builder writes.
	for _, write := range []func() error{func() error {
		_, e := client.NativeEmployee.Create().SetName("Anna").SetPassword("plaintext").Save(ctx)
		return e
	}, func() error {
		_, e := client.NativeEmployee.Create().SetName("Anna").SetSalary(orm.Decimal("1.234")).Save(ctx)
		return e
	}, func() error {
		_, e := client.NativeEmployee.Create().SetName("Anna").SetStatus("deleted").Save(ctx)
		return e
	}, func() error {
		_, e := client.NativeEmployee.Create().SetName("Anna").SetSkills(orm.Set(`["secret"]`)).Save(ctx)
		return e
	}} {
		if e := write(); e == nil {
			t.Fatal("unsafe write accepted")
		}
	}
	for _, filter := range []*Expression{leaf("status", Eq, "removed"), leaf("skills", ContainsAny, []string{"private"}), leaf("salary", Eq, "1.001"), leaf("birth_date", Eq, "2024-01-01T00:00:00Z"), leaf("work_start", Eq, "12:00:00.1234567"), leaf("password", Eq, "guess")} {
		if _, e = g.Query(ctx, actor, Request{Filters: filter}); !errors.Is(e, ErrQuery) {
			t.Fatal(e)
		}
	}
}
func TestSelectorDoesNotRunTableActionsOrIdentity(t *testing.T) {
	var fetched Criteria
	source := base()
	source.fetch = func(_ context.Context, c Criteria) ([]Row, error) {
		fetched = c
		return []Row{{"id": 7, "name": "Engineering", "salary": 90000}}, nil
	}
	c := config()
	c.Policy = PolicyFunc(allPolicy)
	c.Identity = &Identity{Fields: []string{"id"}, Resolve: func(context.Context, auth.Principal, Row) (string, error) { t.Fatal("identity called"); return "", nil }}
	c.Actions = []Action{{ID: "edit", Enabled: true, Placement: RowPlacement, Binding: binding(t), Route: "employees.edit", CanExecute: func(context.Context, auth.Principal, string, Row) (Availability, error) {
		t.Fatal("row action called")
		return Availability{}, nil
	}}}
	// Table conditions and technical identity must not participate in options.

	target := newGrid(t, c, source)
	c = config()
	c.Policy = PolicyFunc(allPolicy)
	c.Relations = []RelationOptions{{Field: "department", Target: target, ValueField: "id", LabelField: "name", Binding: binding(t), Route: "employees.edit"}}
	g := newGrid(t, c, relationSource())
	out, e := g.Options(ctx, actor, "department", OptionsRequest{Search: "Eng"})
	if e != nil {
		t.Fatal(e)
	}
	if len(out.Options) != 1 || len(fetched.Fields) != 2 || !slices.Contains(fetched.Fields, "name") || !slices.Contains(fetched.Fields, "id") {
		t.Fatal(out, fetched)
	}
	b, _ := json.Marshal(out)
	if strings.Contains(string(b), "salary") {
		t.Fatal(string(b))
	}
}
func TestTemplateCompatibilityCodes(t *testing.T) {
	g := newGrid(t, config(), base())
	s, _ := g.Schema(ctx, actor)
	valid := Template{Version: Version, GridID: "employees", Name: "Active", SchemaVersion: s.SchemaVersion, Query: Request{Filters: leaf("status", Eq, "active")}}
	for _, tt := range []struct {
		change func(*Template)
		code   string
	}{{func(t *Template) { t.Query.Filters = leaf("removed", Eq, "x") }, "filter_incompatible"}, {func(t *Template) { t.Query.Filters = leaf("status", Eq, "removed") }, "filter_incompatible"}, {func(t *Template) { t.Query.Sort = []Sort{{Field: "removed", Direction: Asc}} }, "sort_incompatible"}, {func(t *Template) { t.SchemaVersion = "old" }, "schema_changed"}, {func(t *Template) { t.Version = "unknown" }, "invalid_template"}, {func(t *Template) { t.Columns = []string{"salary", "salary"} }, "column_unavailable"}} {
		copy := cloneJSON(valid)
		tt.change(&copy)
		_, e := g.ApplyTemplate(ctx, actor, copy)
		var structured *TemplateError
		if !errors.As(e, &structured) || structured.Code != tt.code || !errors.Is(e, ErrQuery) {
			t.Fatal(e)
		}
	}
}

func TestSelectorBulkPlanUsesOnlyRequestedFields(t *testing.T) {
	source := base()
	source.fetch = func(context.Context, Criteria) ([]Row, error) { return []Row{{"id": 1, "name": "Engineering"}}, nil }
	targetPolicy := &selectorPolicy{}
	c := config()
	c.Fields = []FieldOptions{{ID: "id", Views: &Views{}, Sortable: Bool(false)}, {ID: "name", Views: &Views{Detail: true}, Filterable: Bool(true)}}
	c.Policy = targetPolicy
	target := newGrid(t, c, source)
	c = config()
	c.Policy = PolicyFunc(allPolicy)
	c.Relations = []RelationOptions{{Field: "department", Target: target, ValueField: "id", LabelField: "name", Binding: binding(t), Route: "employees.edit"}}
	g := newGrid(t, c, relationSource())
	if _, e := g.Options(ctx, actor, "department", OptionsRequest{Search: "Eng"}); e != nil {
		t.Fatal(e)
	}
	if len(targetPolicy.plans) != 1 {
		t.Fatal(targetPolicy.plans)
	}
	for _, a := range targetPolicy.plans[0] {
		if a.Field != "" && a.Field != "id" && a.Field != "name" || a.Operation != Read && a.Operation != FilterPermission {
			t.Fatal(a)
		}
	}
	targetPolicy.short = true
	if _, e := g.Options(ctx, actor, "department", OptionsRequest{}); !errors.Is(e, ErrConfiguration) {
		t.Fatal(e)
	}
	targetPolicy.short = false
	targetPolicy.err = errors.New("store failure")
	if _, e := g.Options(ctx, actor, "department", OptionsRequest{}); e == nil {
		t.Fatal("store error")
	}
	for _, search := range []string{strings.Repeat("a", MaxText+1), string([]byte{255}), "x\x00y"} {
		if _, e := g.Options(ctx, actor, "department", OptionsRequest{Search: search}); !errors.Is(e, ErrQuery) {
			t.Fatal(e)
		}
	}
}

type selectorPolicy struct {
	plans [][]Access
	short bool
	err   error
}

func (p *selectorPolicy) Allow(context.Context, auth.Principal, Access) (bool, error) {
	panic("unexpected individual authorization")
}
func (p *selectorPolicy) AllowMany(_ context.Context, _ auth.Principal, a []Access) ([]bool, error) {
	p.plans = append(p.plans, slices.Clone(a))
	out := make([]bool, len(a))
	for i := range out {
		out[i] = true
	}
	if p.short {
		out = nil
	}
	return out, p.err
}

func BenchmarkDedicatedRelationOptions(b *testing.B) {
	source := base()
	source.count = func(Criteria) (int, error) { return 25, nil }
	source.fetch = func(context.Context, Criteria) ([]Row, error) {
		rows := make([]Row, 25)
		for i := range rows {
			rows[i] = Row{"id": i + 1, "name": "Engineering"}
		}
		return rows, nil
	}
	c := config()
	c.Policy = PolicyFunc(allPolicy)
	target, e := New(c, source)
	if e != nil {
		b.Fatal(e)
	}
	c.Relations = []RelationOptions{{Field: "department", Target: target, ValueField: "id", LabelField: "name", Binding: binding(b), Route: "employees.edit"}}
	g, e := New(c, relationSource())
	if e != nil {
		b.Fatal(e)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, e := g.Options(ctx, actor, "department", OptionsRequest{Search: "Eng"}); e != nil {
			b.Fatal(e)
		}
	}
}

func TestPasswordCannotBeReintroducedThroughGridOverrides(t *testing.T) {
	client, _ := ormFixture(t)
	source, e := Orm[models.NativeEmployee](client)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = New(Config{ID: "native_employees", Policy: PolicyFunc(allPolicy), Fields: []FieldOptions{{ID: "password", Views: &Views{Table: true, Detail: true, Export: true}}}}, source); !errors.Is(e, ErrConfiguration) {
		t.Fatal(e)
	}
}

func TestNativeGraphRejectsUnsupportedStorageDialect(t *testing.T) {
	db, _, e := sqlmock.New()
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	for _, dialect := range []string{"sqlite3", "mysql"} {
		if _, e = models.NewClient(db, dialect); !errors.Is(e, orm.ErrConfiguration) {
			t.Fatal(dialect, e)
		}
	}
}
