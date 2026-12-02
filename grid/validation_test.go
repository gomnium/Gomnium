package grid

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestTypedFilterValues(t *testing.T) {
	cases := []struct {
		f         Field
		good, bad []any
	}{
		{Field{Type: String}, []any{"Anna"}, []any{nil, 1, "a\x00", strings.Repeat("a", 513)}},
		{Field{Type: Integer}, []any{0, -1, json.Number("18446744073709551615")}, []any{"1", 1.5, json.Number("1e2"), json.Number("18446744073709551616")}},
		{Field{Type: Float}, []any{3.5, json.Number("1e3")}, []any{"3", json.Number("1e9999")}},
		{Field{Type: Decimal, Precision: 12, Scale: 2}, []any{"3000.00", "-0.25"}, []any{3, "NaN", "001.20", "1.234", "1234567890123.00"}},
		{Field{Type: Boolean}, []any{true, false}, []any{"true", 1}},
		{Field{Type: Date}, []any{"2026-10-31"}, []any{"2026-02-30", 1}},
		{Field{Type: Time}, []any{"12:34:56"}, []any{"24:00:00", 1}},
		{Field{Type: DateTime}, []any{"2026-10-31T12:34:56.123Z"}, []any{"2026-10-31", 1}},
		{Field{Type: Enum, Values: []string{"active", "archived"}}, []any{"active"}, []any{"unknown", 1}},
		{Field{Type: Set, Values: []string{"a", "b"}}, []any{"a"}, []any{"c", 1}},
		{Field{Type: UUID}, []any{"a0000000-0000-0000-0000-000000000001"}, []any{"invalid", "z0000000-0000-0000-0000-000000000001", 1}},
		{Field{Type: Relation, Relation: &Relationship{ValueType: Integer}}, []any{1}, []any{"1"}},
		{Field{Type: JSON}, nil, []any{map[string]string{"key": "value"}}},
	}
	for _, tc := range cases {
		for _, v := range tc.good {
			if e := validateValue(tc.f, raw(v)); e != nil {
				t.Fatal(tc.f, v, e)
			}
		}
		for _, v := range tc.bad {
			if e := validateValue(tc.f, raw(v)); e == nil {
				t.Fatal(tc.f, v)
			}
		}
		if OperatorsFor(tc.f.Type, true) == nil {
			t.Fatal(tc.f)
		}
	}
	for _, r := range []json.RawMessage{json.RawMessage(`bad`), json.RawMessage(`1 2`), json.RawMessage(strings.Repeat("a", 3000))} {
		if e := validateValue(Field{Type: String}, r); e == nil {
			t.Fatal(r)
		}
	}
}
func TestFilterResourceLimits(t *testing.T) {
	s := base()
	s.d.Fields = append(s.d.Fields, Field{ID: "nullable", Type: String, Nullable: true, FilterOperators: OperatorsFor(String, true)}, Field{ID: "tags", Type: Set, Values: []string{"a", "b"}, FilterOperators: OperatorsFor(Set, false)})
	c := config()
	c.Policy = PolicyFunc(allPolicy)
	g := newGrid(t, c, s)
	for _, e := range []Expression{{Field: "nullable", Operator: IsNull}, {Field: "nullable", Operator: IsNotNull}, {Field: "tags", Operator: IsEmpty}, *leaf("tags", ContainsAny, []string{"a"}), *leaf("tags", ContainsAll, []string{"a", "b"})} {
		if err := g.validateExpression(&e, nil); err != nil {
			t.Fatal(e, err)
		}
	}
	tooMany := Expression{And: []Expression{}}
	for i := 0; i < MaxFilters+1; i++ {
		tooMany.And = append(tooMany.And, *leaf("name", Eq, "a"))
	}
	deep := *leaf("name", Eq, "a")
	for i := 0; i < MaxDepth; i++ {
		deep = Expression{Or: []Expression{deep}}
	}
	wide := *leaf("salary", In, make([]int, MaxValues+1))
	for _, e := range []Expression{tooMany, deep, wide, {And: []Expression{*leaf("name", Eq, "a")}, Operator: Eq}, {Field: "nullable", Operator: IsNull, Value: raw(true)}, {Field: "name", Operator: Eq}} {
		if err := g.validateExpression(&e, nil); err == nil {
			t.Fatal(e)
		}
	}
}
