package generate

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/gomnium/gomnium/orm"
)

func TestRuntimeInventoryPreservesSafeMetadataAndNamedUniqueKeys(t *testing.T) {
	text := localDeclaration("Code string `orm:\"unique:unique_code\"`; Private string `json:\"-\"`; Secret string `orm:\"sensitive\"`; Token string `orm:\"writeonly\"`; ManagerID *int; Manager *User `orm:\"relation:belongsTo;ref:Reports;fk:ManagerID\" json:\"supervisor\"`; Reports []*User `orm:\"relation:hasMany;ref:Manager\" json:\"-\"`")
	g, e := parse(input(t, text))
	if e != nil {
		t.Fatal(e)
	}
	if e = g.applyMetadata(map[string]ModelMetadata{"User": {Localization: &ModelLocalization{ID: "person", Language: "en", Title: "People"}}}); e != nil {
		t.Fatal(e)
	}
	encoded, e := strconv.Unquote(g.inventory(g.Models[0]))
	if e != nil {
		t.Fatal(e)
	}
	var m orm.Metadata
	if e = json.Unmarshal([]byte(encoded), &m); e != nil {
		t.Fatal(e)
	}
	if m.ID != "person" || m.TitleKey != "models.person.title" {
		t.Fatal(m)
	}
	found := false
	for _, f := range m.Fields {
		if f.Name == "Code" && !f.Unique {
			t.Fatal("named single-column unique key lost")
		}
		if f.Relation != nil {
			found = true
			if f.ID != "supervisor" || !f.Nullable || f.Relation.Target != "person" {
				t.Fatal(f)
			}
		}
		if f.Name == "Private" || f.Name == "Secret" || f.Name == "Token" || f.Name == "Reports" {
			t.Fatal("private metadata leaked", f)
		}
	}
	if !found || strings.Contains(encoded, `"Default":null`) {
		t.Fatal(m)
	}
	// Partial unique indexes do not promise a globally unique selector key.
	for i := range g.Models[0].Indexes {
		g.Models[0].Indexes[i].Where = "code <> ''"
	}
	encoded, _ = strconv.Unquote(g.inventory(g.Models[0]))
	_ = json.Unmarshal([]byte(encoded), &m)
	for _, f := range m.Fields {
		if f.Name == "Code" && f.Unique {
			t.Fatal("partial uniqueness became global")
		}
	}
}

func TestExposureInventoryAndPrivateCompatibility(t *testing.T) {
	source := localDeclaration("Name string; Salary int `orm:\"exposure:protected\"`; Secret string `orm:\"exposure:private\"`; Hash string `orm:\"sensitive\"`; Hidden string `json:\"-\"`; Token string `orm:\"writeonly\"`")
	g, err := parse(input(t, source))
	if err != nil {
		t.Fatal(err)
	}
	if err = g.applyMetadata(nil); err != nil {
		t.Fatal(err)
	}
	encoded, err := strconv.Unquote(g.inventory(g.Models[0]))
	if err != nil {
		t.Fatal(err)
	}
	var m orm.Metadata
	if err = json.Unmarshal([]byte(encoded), &m); err != nil {
		t.Fatal(err)
	}
	if len(m.Fields) != 3 || m.Fields[2].Name != "Salary" || m.Fields[2].Exposure != orm.Protected {
		t.Fatal(m)
	}
	for _, f := range m.Fields {
		if f.Name == "Secret" || f.Name == "Hash" || f.Name == "Hidden" || f.Name == "Token" {
			t.Fatal(f)
		}
	}
	schema, err := g.schema()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(schema), `ormSensitiveField{field.Int("salary")}`) {
		t.Fatal(string(schema))
	}
	for _, declaration := range []string{
		"Bad string `orm:\"exposure:unknown\"`", "Bad string `orm:\"exposure:protected;sensitive\"`",
		"Bad string `orm:\"exposure:protected;writeonly\"`", "Bad string `orm:\"exposure:protected\" json:\"-\"`",
		"Bad []byte `orm:\"exposure:protected\"`",
	} {
		if _, err := parse(input(t, localDeclaration(declaration))); err == nil {
			t.Fatal("unsafe exposure accepted", declaration)
		}
	}
	// A private field cannot acquire localization descriptors through overrides.
	g, err = parse(input(t, source))
	if err != nil {
		t.Fatal(err)
	}
	err = g.applyMetadata(map[string]ModelMetadata{"User": {Localization: &ModelLocalization{ID: "users", Language: "en", Title: "Users", Fields: map[string]FieldLocalization{"Secret": {ID: "secret", Label: "Secret"}}}}})
	if err == nil {
		t.Fatal("private descriptor accepted")
	}
}

func TestProtectedPasswordAndPublicLocalizationRemainDenied(t *testing.T) {
	g, err := parse(input(t, localDeclaration("Password string `orm:\"exposure:protected\"`")))
	if err != nil {
		t.Fatal(err)
	}
	if err = g.applyMetadata(map[string]ModelMetadata{"User": {Fields: map[string]FieldMetadata{"Password": {Type: orm.TypePassword}}}}); err == nil {
		t.Fatal("protected password accepted")
	}
	g, err = parse(input(t, localDeclaration("Salary int `orm:\"exposure:protected\"`")))
	if err != nil {
		t.Fatal(err)
	}
	if err = g.applyMetadata(map[string]ModelMetadata{"User": {Localization: &ModelLocalization{ID: "users", Language: "en", Title: "Users", Public: true, External: true, DiscoverFields: true, Fields: map[string]FieldLocalization{"Salary": {ID: "salary", Label: "Salary", Public: true, External: true}}}}}); err != nil {
		t.Fatal(err)
	}
	for _, d := range g.Descriptors {
		if strings.Contains(d.Key, ".salary.") && (d.Public || d.External) {
			t.Fatal(d)
		}
	}
}
