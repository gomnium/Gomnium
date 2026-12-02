package generate

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/gomnium/gomnium/locale"
)

func labels() *ModelLocalization {
	return &ModelLocalization{ID: "employee", Language: "en", Title: "Employees", Description: "People", Public: true, External: true, Fields: map[string]FieldLocalization{"Name": {ID: "first_name", Label: "First name", Help: "Given name", Public: true, External: true}}}
}
func TestGeneratedLocalizationUsesDiscoveredPackage(t *testing.T) {
	o, dir := layout(t)
	o.Source = dir
	put(t, filepath.Join(dir, "models.go"), localDeclaration("Name string; Password string `orm:\"sensitive;writeonly\"`"))
	o.Metadata = map[string]ModelMetadata{"User": {Localization: labels()}}
	if e := Generate(o); e != nil {
		t.Fatal(e)
	}
	if e := Check(o); e != nil {
		t.Fatal(e)
	}
	g, e := parse(dir)
	if e != nil {
		t.Fatal(e)
	}
	if e = g.applyMetadata(o.Metadata); e != nil {
		t.Fatal(e)
	}
	descriptors := g.Descriptors
	m := &locale.Metadata{}
	if e = m.Register(descriptors...); e != nil {
		t.Fatal(e)
	}
	if len(descriptors) != 4 || descriptors[0].Key != "models.employee.description" {
		t.Fatal(descriptors)
	}
	for _, d := range descriptors {
		if strings.Contains(d.Key, "password") {
			t.Fatal("sensitive metadata leaked")
		}
	}
	// Move and rename a Go scalar while retaining its authored public ID.
	if e = os.Rename(filepath.Join(dir, "models.go"), filepath.Join(dir, "employee.go")); e != nil {
		t.Fatal(e)
	}
	put(t, filepath.Join(dir, "employee.go"), localDeclaration("GivenName string; Password string `orm:\"sensitive;writeonly\"`"))
	meta := labels()
	field := meta.Fields["Name"]
	delete(meta.Fields, "Name")
	meta.Fields["GivenName"] = field
	o.Metadata["User"] = ModelMetadata{Localization: meta}
	if e = Generate(o); e != nil {
		t.Fatal(e)
	}
	g, e = parse(dir)
	if e != nil {
		t.Fatal(e)
	}
	if e = g.applyMetadata(o.Metadata); e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(descriptors, g.Descriptors) {
		t.Fatal("unstable IDs across regeneration")
	}
	// Execute generated descriptors and registration, not just string inspection.
	put(t, filepath.Join(dir, "metadata_test.go"), `package models
import("testing";"github.com/gomnium/gomnium/locale")
func TestDescriptors(t *testing.T){m:=&locale.Metadata{};if e:=m.Register(LocalizationDescriptors()...);e!=nil{t.Fatal(e)};if len(m.Descriptors())!=4{t.Fatal(m.Descriptors())};d:=LocalizationDescriptors();d[0].Public=false;if !LocalizationDescriptors()[0].Public{t.Fatal("mutable descriptor")}}
`)
	cmd := exec.Command("go", "test", "-mod=readonly", "-buildvcs=false", ".")
	cmd.Dir = dir
	if out, e := cmd.CombinedOutput(); e != nil {
		t.Fatalf("execute generated metadata: %s: %v", out, e)
	}
	// Removed field with retained metadata is an explicit generation error.
	put(t, filepath.Join(dir, "employee.go"), localDeclaration("Password string `orm:\"sensitive;writeonly\"`"))
	if Generate(o) == nil {
		t.Fatal("missing field silently accepted")
	}
	delete(meta.Fields, "GivenName")
	g, e = parse(dir)
	if e != nil {
		t.Fatal(e)
	}
	if e = g.applyMetadata(o.Metadata); e != nil {
		t.Fatal(e)
	}
	if len(g.Descriptors) != 2 {
		t.Fatal(g.Descriptors)
	}
}
func TestLocalizationEligibilityAndConflicts(t *testing.T) {
	for _, change := range []func(*ModelLocalization){
		func(m *ModelLocalization) { m.ID = "invalid ID" }, func(m *ModelLocalization) { m.Language = "EN" }, func(m *ModelLocalization) { m.Title = "" }, func(m *ModelLocalization) { m.Description = "{{call .Secret}}" },
		func(m *ModelLocalization) { m.Fields["Missing"] = FieldLocalization{ID: "missing", Label: "Missing"} }, func(m *ModelLocalization) {
			m.Fields["Password"] = FieldLocalization{ID: "password", Label: "Password", Public: true}
		},
		func(m *ModelLocalization) { m.Fields["Token"] = FieldLocalization{ID: "token", Label: "Token"} }, func(m *ModelLocalization) { f := m.Fields["Name"]; f.ID = "id!"; m.Fields["Name"] = f }, func(m *ModelLocalization) { f := m.Fields["Name"]; f.Help = "{{bad}}"; m.Fields["Name"] = f },
		func(m *ModelLocalization) { m.Fields["ID"] = FieldLocalization{ID: "first_name", Label: "Duplicate"} },
	} {
		g, e := parse(input(t, localDeclaration("Name string; Password string `orm:\"sensitive\"`; Token string `orm:\"writeonly\"`")))
		if e != nil {
			t.Fatal(e)
		}
		m := labels()
		change(m)
		if g.applyMetadata(map[string]ModelMetadata{"User": {Localization: m}}) == nil {
			t.Fatal("invalid localization accepted", m)
		}
	}
	g, e := parse(input(t, localDeclaration("Name string")))
	if e != nil {
		t.Fatal(e)
	}
	if e = g.localize(g.Models[0], labels()); e != nil {
		t.Fatal(e)
	}
	if e = g.localize(g.Models[0], labels()); e == nil {
		t.Fatal("duplicate model ID accepted")
	}
	g.Descriptors = nil
	m := labels()
	m.Public = false
	m.External = false
	if e = g.localize(g.Models[0], m); e != nil {
		t.Fatal(e)
	}
	for _, d := range g.Descriptors {
		if d.Public || d.External {
			t.Fatal("field upgraded model eligibility")
		}
	}
}

func localDeclaration(body string) string {
	return "package models\nimport \"github.com/gomnium/gomnium/orm\"\ntype User struct{orm.Model;ID int;" + body + "}"
}
