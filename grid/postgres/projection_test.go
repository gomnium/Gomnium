package postgres

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gomnium/gomnium/grid"
)

func TestProjectionBindsDatesAndGridFields(t *testing.T) {
	db, _, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	desc := grid.Description{Fields: []grid.Field{{ID: "created", Type: grid.DateTime}, {ID: "count", Type: grid.Integer}, {ID: "name", Type: grid.String}}}
	src, err := NewProjection(db, "SELECT id FROM example", desc)
	if err != nil {
		t.Fatal(err)
	}
	f := sqlFilter{source: src}
	e := grid.Expression{And: []grid.Expression{{Field: "created", Operator: grid.Between, Value: json.RawMessage(`["2026-03-04T00:00:00Z","2026-03-05T00:00:00Z"]`)}, {Field: "count", Operator: grid.Eq, Value: json.RawMessage(`12`)}, {Field: "name", Operator: grid.ContainsFold, Value: json.RawMessage(`"B & B"`)}}}
	got, err := f.expression(e)
	want := `(projected."created" BETWEEN $1::text::timestamptz AND $2::text::timestamptz AND projected."count"=$3::text::numeric AND strpos(lower(projected."name"),lower($4::text))>0)`
	if err != nil || got != want || len(f.args) != 4 || f.args[2] != "12" || f.args[3] != "B & B" {
		t.Fatalf("projection %q %v", got, err)
	}
	if _, err = f.expression(grid.Expression{Field: "not_declared", Operator: grid.Eq, Value: json.RawMessage(`1`)}); !errors.Is(err, grid.ErrQuery) {
		t.Fatal("unknown field accepted")
	}
}
