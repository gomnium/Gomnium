package generate

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/gomnium/gomnium/orm"
)

func TestLogicalFieldGeneration(t *testing.T) {
	source := declaration(`Name string; Description string; Password string; Salary orm.Decimal ` + "`orm:\"default:0.00;min:0;max:999.99\"`" + `; BirthDate *orm.Date; WorkStart orm.Time ` + "`orm:\"default:00:00:00\"`" + `; Status string ` + "`orm:\"default:active\"`" + `; Skills orm.Set ` + "`orm:\"default:[]\"`" + `; Extra *orm.JSON; CreatedAt time.Time`)
	g, e := parse(input(t, source))
	if e != nil {
		t.Fatal(e)
	}
	min, max := 0, 2
	meta := map[string]ModelMetadata{"User": {Localization: &ModelLocalization{ID: "user", Language: "en", Title: "Users", DiscoverFields: true, Fields: map[string]FieldLocalization{"Status": {ID: "status", Label: "Status", Values: map[string]string{"active": "Active"}}}}, Fields: map[string]FieldMetadata{"Description": {Type: orm.TypeText}, "Password": {Type: orm.TypePassword}, "Salary": {Precision: 5, Scale: 2}, "Status": {Type: orm.TypeEnum, Values: []string{"active", "archived"}}, "Skills": {Values: []string{"go", "sql"}, MinSelections: &min, MaxSelections: &max}, "CreatedAt": {Type: orm.TypeDateTime}}}}
	if e = g.applyMetadata(meta); e != nil {
		t.Fatal(e)
	}
	g.EntPackage = "example.test/models/ent"
	schema, e := g.schema()
	if e != nil {
		t.Fatal(e)
	}
	facade, e := g.facade()
	if e != nil {
		t.Fatal(e)
	}
	for _, v := range []string{`numeric(5,2)`, `time without time zone`, `timestamptz`, `jsonb_array_length`, `user_status_choices`, `orm.ErrCredentialWrite`, `.Sensitive()`, `.GoType(orm.Date(""))`} {
		if !strings.Contains(string(schema), v) {
			t.Fatal(v, string(schema))
		}
	}
	if !strings.Contains(string(facade), "orm.SetField") {
		t.Fatal(string(facade))
	}
	var quoted string
	if e = json.Unmarshal([]byte(g.inventory(g.Models[0])), &quoted); e != nil {
		t.Fatal(e)
	}
	var d orm.Metadata
	if e = json.Unmarshal([]byte(quoted), &d); e != nil {
		t.Fatal(e)
	}
	for _, f := range d.Fields {
		if f.ID == "password" {
			t.Fatal(f)
		}
		if f.ID == "status" && (f.Type != "enum" || f.Choices[0].LabelKey != "models.user.fields.status.values.active") {
			t.Fatal(f)
		}
	}
}
func TestLogicalMetadataRejectsInvalidConfiguration(t *testing.T) {
	min, max := -1, 4
	tests := []struct {
		body string
		meta FieldMetadata
	}{
		{"Value string", FieldMetadata{Precision: 2}},
		{"Value string", FieldMetadata{Type: "unknown"}}, {"Value string", FieldMetadata{Type: orm.TypeDate}},
		{"Value orm.Decimal", FieldMetadata{}}, {"Value orm.Decimal", FieldMetadata{Precision: 1001}}, {"Value orm.Decimal", FieldMetadata{Precision: 3, Scale: 4}},
		{"Value string", FieldMetadata{Type: orm.TypeText, Precision: 2}}, {"Value string", FieldMetadata{Type: orm.TypeText, Values: []string{"a"}}},
		{"Value string", FieldMetadata{Type: orm.TypeEnum}}, {"Value string", FieldMetadata{Type: orm.TypeEnum, Values: []string{"a", "a"}}}, {"Value string", FieldMetadata{Type: orm.TypeEnum, Values: []string{""}}},
		{"Value string", FieldMetadata{Type: orm.TypeEnum, Values: []string{"a"}, ValueLabelKeys: map[string]string{"a": "bad key"}}}, {"Value string", FieldMetadata{Type: orm.TypeEnum, Values: []string{"a"}, ValueLabelKeys: map[string]string{"b": "values.b"}}},
		{"Value orm.Set", FieldMetadata{Values: []string{"a"}, MinSelections: &min}},
		{"Value orm.Set", FieldMetadata{Values: []string{"a"}, MinSelections: &max}}, {"Value orm.Set", FieldMetadata{Values: []string{"a"}, MaxSelections: &max}},
		{"Value string `orm:\"required\"`", FieldMetadata{Type: orm.TypePassword}}, {"Value string `orm:\"default:private\"`", FieldMetadata{Type: orm.TypeEnum, Values: []string{"a"}}},
		{"Value orm.Decimal `orm:\"default:1.001\"`", FieldMetadata{Precision: 5, Scale: 2}}, {"Value orm.Date `orm:\"default:2023-02-29\"`", FieldMetadata{}},
		{"Value orm.Time `orm:\"default:25:00:00\"`", FieldMetadata{}}, {"Value orm.JSON `orm:\"default:bad\"`", FieldMetadata{}}, {"Value orm.Set `orm:\"default:[1]\"`", FieldMetadata{Values: []string{"a"}}},
	}
	for _, tt := range tests {
		g, e := parse(input(t, declaration(tt.body)))
		if e != nil {
			t.Fatal(e)
		}
		if e = g.applyMetadata(map[string]ModelMetadata{"User": {Fields: map[string]FieldMetadata{"Value": tt.meta}}}); e == nil {
			t.Fatal(tt)
		}
	}
	for _, k := range []string{"", strings.Repeat("a", 257), "bad key"} {
		if validKey(k) {
			t.Fatal(k)
		}
	}
	// Default codecs are validated even when associated metadata is absent.
	for _, base := range []string{"orm.Date", "orm.Time", "orm.Decimal", "orm.Set", "orm.JSON"} {
		f := field{Base: base, Logical: strings.ToLower(strings.TrimPrefix(base, "orm.")), Precision: 5, Scale: 2, Values: []string{"a"}, Tags: map[string]string{"default": "invalid"}}
		g := graph{Models: []model{{Name: "User", Fields: []field{f}}}}
		if _, e := g.schema(); e == nil {
			t.Fatal(base)
		}
	}
}
