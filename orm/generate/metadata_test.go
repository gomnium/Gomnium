package generate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"entgo.io/ent/entc/gen"
)

const sharedModels = `package models
import ("github.com/gomnium/gomnium/orm";"github.com/google/uuid";"time")
type User struct { orm.Model; ID uuid.UUID ` + "`orm:\"default:new\"`" + `; Credential *Credential ` + "`orm:\"relation:hasOne;ref:User\"`" + ` }
type Credential struct { orm.Model; ID uuid.UUID ` + "`orm:\"column:user_id;immutable\"`" + `; Name string; Active bool; CreatedAt time.Time ` + "`orm:\"default:now\"`" + `; User *User ` + "`orm:\"relation:belongsTo;ref:Credential;fk:ID\"`" + ` }
`

func TestSharedKeyAndMetadataGeneration(t *testing.T) {
	o, _ := layout(t)
	put(t, o.Source, sharedModels)
	o.Upsert = true
	o.Metadata = map[string]ModelMetadata{
		"Credential": {
			Fields:  map[string]FieldMetadata{"Name": {PostgresType: PostgresText}, "CreatedAt": {PostgresType: PostgresTimestampTZ, Default: ClockTimestamp}},
			Checks:  map[string]string{"name_bound": "octet_length(name) <= 512"},
			Indexes: []IndexMetadata{{Name: "active_name", Fields: []string{"Name", "Active"}, Unique: true, Where: "active"}},
		},
		"User": {ForeignKeys: map[string]string{"Credential": "credentials_user_fk"}},
	}
	if err := Generate(o); err != nil {
		t.Fatal(err)
	}
	if err := Check(o); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(o.Output)
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"func (m *Credential) SetUser", "func (m *User) SetCredential"} {
		if strings.Contains(string(data), method) {
			t.Fatal("shared key association is mutable", method)
		}
	}
	for _, expected := range []string{"if !ormCredentialValidID(m.ID)", "return orm.ErrPrimaryKey"} {
		if !strings.Contains(string(data), expected) {
			t.Fatal("assigned ID validation missing")
		}
	}
	data, err = os.ReadFile(filepath.Join(o.EntTarget, "credential_create.go"))
	if err != nil || !strings.Contains(string(data), "OnConflict") {
		t.Fatal("native upsert unavailable", err)
	}
	data, err = os.ReadFile(filepath.Join(o.EntTarget, "credential_query.go"))
	if err != nil || strings.Contains(string(data), "foreignKeys...") {
		t.Fatal("shared key query generation failed", err)
	}
	before := snapshot(t, o)
	o.Metadata["Absent"] = ModelMetadata{}
	if Generate(o) == nil {
		t.Fatal("unknown metadata accepted")
	}
	expectSame(t, o, before)
}

func TestMetadataValidation(t *testing.T) {
	for _, meta := range []map[string]ModelMetadata{
		{"Missing": {}},
		{"Credential": {Fields: map[string]FieldMetadata{"Missing": {}}}},
		{"Credential": {Fields: map[string]FieldMetadata{"Name": {PostgresType: "text); DROP TABLE users"}}}},
		{"Credential": {Fields: map[string]FieldMetadata{"Active": {PostgresType: PostgresText}}}},
		{"Credential": {Fields: map[string]FieldMetadata{"Name": {PostgresType: PostgresTimestampTZ}}}},
		{"Credential": {Fields: map[string]FieldMetadata{"Name": {Default: ClockTimestamp}}}},
		{"Credential": {Fields: map[string]FieldMetadata{"CreatedAt": {Default: "now()"}}}},
		{"Credential": {Checks: map[string]string{"invalid name": "true"}}},
		{"Credential": {Checks: map[string]string{"empty": " "}}},
		{"Credential": {Checks: map[string]string{strings.Repeat("x", 64): "true"}}},
		{"Credential": {Indexes: []IndexMetadata{{Name: "empty"}}}},
		{"Credential": {Indexes: []IndexMetadata{{Name: strings.Repeat("x", 64), Fields: []string{"Name"}}}}},
		{"Credential": {Indexes: []IndexMetadata{{Name: "blank_predicate", Fields: []string{"Name"}, Where: " "}}}},
		{"Credential": {Indexes: []IndexMetadata{{Name: "bad name", Fields: []string{"Name"}}}}},
		{"Credential": {Indexes: []IndexMetadata{{Name: "missing", Fields: []string{"Missing"}}}}},
		{"Credential": {Indexes: []IndexMetadata{{Name: "repeated", Fields: []string{"Name", "Name"}}}}},
		{"Credential": {Indexes: []IndexMetadata{{Name: "duplicate", Fields: []string{"Name"}}, {Name: "duplicate", Fields: []string{"Active"}}}}},
		{"Credential": {ForeignKeys: map[string]string{"User": "invalid_side"}}},
		{"User": {ForeignKeys: map[string]string{"Missing": "unknown"}}},
		{"User": {ForeignKeys: map[string]string{"Credential": "invalid symbol"}}},
		{"User": {ForeignKeys: map[string]string{"Credential": strings.Repeat("x", 64)}}},
	} {
		g, err := parse(input(t, sharedModels))
		if err != nil {
			t.Fatal(err)
		}
		if err := g.applyMetadata(meta); err == nil {
			t.Fatal("invalid metadata accepted", meta)
		}
	}
	for _, source := range []string{
		strings.Replace(sharedModels, "column:user_id;immutable", "column:user_id", 1),
		strings.Replace(sharedModels, "column:user_id;immutable", "column:user_id;immutable;default:new", 1),
		strings.Replace(sharedModels, "*Credential", "[]*Credential", 1),
		strings.Replace(sharedModels, "default:new", "readonly", 1),
		strings.Replace(sharedModels, "default:new", "default:other", 1),
		strings.Replace(sharedModels, "ID uuid.UUID `orm:\"default:new\"`", "ID int", 1),
	} {
		if _, err := parse(input(t, source)); err == nil {
			t.Fatal("invalid shared ID accepted", source)
		}
	}
	for _, source := range []string{
		declaration("CreatedAt time.Time"),
		declaration("CreatedAt *time.Time"),
	} {
		g, err := parse(input(t, source))
		if err != nil {
			t.Fatal(err)
		}
		if g.applyMetadata(map[string]ModelMetadata{"User": {Fields: map[string]FieldMetadata{"CreatedAt": {Default: ClockTimestamp}}}}) == nil {
			t.Fatal("clock default without matching app default accepted")
		}
	}
}

func TestSharedKeyHookFailsClosed(t *testing.T) {
	g, err := parse(input(t, sharedModels))
	if err != nil {
		t.Fatal(err)
	}
	called := false
	next := gen.GenerateFunc(func(*gen.Graph) error { called = true; return nil })
	if sharedKeys(g)(next).Generate(&gen.Graph{}) == nil || called {
		t.Fatal("unbound ID reached generation")
	}
}
