//go:build integration

package grid

import (
	"encoding/json"
	entsql "entgo.io/ent/dialect/sql"
	"testing"
	"time"

	"github.com/gomnium/gomnium/grid/internal/testing/models"
	"github.com/gomnium/gomnium/orm"
)

// Called by the trusted PostgreSQL fixture after its disposable schema is created.
func exerciseNativePostgres(t *testing.T, client *models.Client) {
	t.Helper()
	ctx := t.Context()
	date, _ := orm.ParseDate("2024-03-31")
	clock, _ := orm.ParseTime("00:00:00.123456")
	set, _ := orm.NewSet("sql", "go")
	extra, _ := orm.ParseJSON(`{"amount":12345678901234567890}`)
	if e := client.WithTx(ctx, nil, func(tx *models.Client) error {
		for i := 0; i < 320; i++ {
			row := models.NativeEmployee{Name: "Anna", Description: "Native proof", Age: 30, Salary: orm.Decimal("9999999999.99"), BirthDate: &date, WorkStart: clock, CreatedAt: time.Date(2024, 3, 31, 1, 30, 0, 0, time.UTC), Status: "active", Skills: set, Extra: &extra}
			if i%2 == 0 {
				row.Status = "archived"
			}
			if e := row.Create(ctx, tx); e != nil {
				return e
			}
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	src, e := Orm[models.NativeEmployee](client)
	if e != nil {
		t.Fatal(e)
	}
	c := config()
	c.ID = "native_employees"
	c.Policy = PolicyFunc(allPolicy)
	c.Fields = []FieldOptions{{ID: "id", Views: &Views{}, Sortable: Bool(false)}}
	g := newGrid(t, c, src)
	filters := &Expression{And: []Expression{*leaf("salary", GTE, "9999999999.99"), *leaf("skills", ContainsAll, []string{"sql", "go"}), *leaf("birth_date", Between, []string{"2024-03-30", "2024-04-01"}), *leaf("work_start", Before, "01:00:00"), *leaf("status", Eq, "active")}}
	page, e := g.Query(ctx, actor, Request{Page: 3, Filters: filters, Sort: []Sort{{Field: "salary", Direction: Desc}, {Field: "name", Direction: Asc}}})
	if e != nil {
		t.Fatal(e)
	}
	if len(page.Rows) != 25 || *page.Pagination.TotalRows != 160 {
		t.Fatal(page)
	}
	b, _ := json.Marshal(page.Rows[0].Values)
	var values map[string]any
	if e = json.Unmarshal(b, &values); e != nil {
		t.Fatal(e)
	}
	if values["salary"] != "9999999999.99" || values["birth_date"] != "2024-03-31" || values["work_start"] != "00:00:00.123456" {
		t.Fatal(string(b))
	}
	for _, condition := range []*Expression{leaf("skills", ContainsAny, []string{"go"}), {Field: "skills", Operator: IsEmpty}, {Field: "extra", Operator: IsNull}} {
		if _, e = g.Query(ctx, actor, Request{Filters: condition}); e != nil {
			t.Fatal(e)
		}
	}
	for _, write := range []func() error{func() error {
		_, e := client.NativeEmployee.Create().SetName("x").SetPassword("plaintext").Save(ctx)
		return e
	}, func() error {
		_, e := client.NativeEmployee.Create().SetName("x").SetSalary(orm.Decimal("1.001")).Save(ctx)
		return e
	}, func() error {
		_, e := client.NativeEmployee.Create().SetName("x").SetStatus("invalid").Save(ctx)
		return e
	}} {
		if e := write(); e == nil {
			t.Fatal("invalid write")
		}
	}
	// The generated database constraint also protects direct SQL enum/set writes.
	if _, e := client.NativeEmployee.Update().Modify(func(u *entsql.UpdateBuilder) { u.Set("status", "invalid") }).Save(ctx); e == nil {
		t.Fatal("database enum constraint")
	}
}
