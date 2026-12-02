package generate

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gomnium/gomnium/locale"
)

func inventory(t *testing.T, source string, meta *ModelLocalization) []locale.Descriptor {
	t.Helper()
	g, err := parse(input(t, localDeclaration(source)))
	if err != nil {
		t.Fatal(err)
	}
	if err = g.applyMetadata(map[string]ModelMetadata{"User": {Localization: meta}}); err != nil {
		t.Fatal(err)
	}
	return g.Descriptors
}
func TestAutomaticFieldInventoryAndExplicitEligibility(t *testing.T) {
	meta := &ModelLocalization{ID: "employee", Language: "en", Public: true, External: true, DiscoverFields: true, Description: "People", Fields: map[string]FieldLocalization{
		"FirstName": {ID: "given_name", Public: true}, "Salary": {Label: "Annual salary", Help: "Annual gross amount", Public: true, External: true}, "InternalNote": {Exclude: true},
	}}
	source := "FirstName string; LastName string; Salary int; InternalNote string; Password string `orm:\"sensitive\"`; Token string `orm:\"writeonly\"`; Ignored string `orm:\"-\"`"
	list := inventory(t, source, meta)
	byKey := map[string]locale.Descriptor{}
	for _, d := range list {
		byKey[d.Key] = d
	}
	if len(list) != 7 {
		t.Fatal(list)
	}
	if byKey["models.employee.title"].Source.Other != "User" || meta.Title != "" {
		t.Fatal("derived title mutated options")
	}
	if byKey["models.employee.fields.given_name.label"].Source.Other != "First name" || !byKey["models.employee.fields.given_name.label"].Public {
		t.Fatal("override/derived label")
	}
	if byKey["models.employee.fields.last_name.label"].Public || byKey["models.employee.fields.id.label"].Public {
		t.Fatal("unclassified fields became public")
	}
	if !byKey["models.employee.fields.salary.help"].External {
		t.Fatal("explicit external eligibility lost")
	}
	for key := range byKey {
		if strings.Contains(key, "password") || strings.Contains(key, "token") || strings.Contains(key, "ignored") || strings.Contains(key, "internal_note") {
			t.Fatal("ineligible field discovered", key)
		}
	}
	if defaultLabel("HTTPServerURL") != "Http server url" || defaultLabel("") != "" {
		t.Fatal("default labels")
	}
	// Changing structure changes the inventory; stable authored IDs survive renames.
	before := inventory(t, "FirstName string; Removed string", &ModelLocalization{ID: "employee", Language: "en", Title: "Employees", DiscoverFields: true, Fields: map[string]FieldLocalization{"FirstName": {ID: "given_name", Label: "First name"}}})
	after := inventory(t, "GivenName string; Added string", &ModelLocalization{ID: "employee", Language: "en", Title: "Employees", DiscoverFields: true, Fields: map[string]FieldLocalization{"GivenName": {ID: "given_name", Label: "First name"}}})
	keys := func(ds []locale.Descriptor) map[string]locale.Descriptor {
		m := map[string]locale.Descriptor{}
		for _, d := range ds {
			m[d.Key] = d
		}
		return m
	}
	old, new := keys(before), keys(after)
	stable := "models.employee.fields.given_name.label"
	if old[stable] != new[stable] {
		t.Fatal("authored ID changed")
	}
	if _, ok := new["models.employee.fields.removed.label"]; ok {
		t.Fatal("removed field retained")
	}
	if _, ok := new["models.employee.fields.added.label"]; !ok {
		t.Fatal("added field undiscovered")
	}
	for _, fields := range []map[string]FieldLocalization{{"Missing": {}}, {"Name": {ID: "id"}}, {"Password": {Public: true}}} {
		g, err := parse(input(t, localDeclaration("Name string; Password string `orm:\"sensitive\"`")))
		if err != nil {
			t.Fatal(err)
		}
		if err = g.applyMetadata(map[string]ModelMetadata{"User": {Localization: &ModelLocalization{ID: "employee", Language: "en", DiscoverFields: true, Fields: fields}}}); err == nil {
			t.Fatal("invalid discovered override accepted", fields)
		}
	}
}
func TestDiscoveredInventoryIsCompiledAndExecuted(t *testing.T) {
	o, dir := layout(t)
	put(t, o.Source, localDeclaration("FirstName string; Secret string `orm:\"sensitive\"`; Salary int `orm:\"exposure:protected\"`; Private string `orm:\"exposure:private\"`"))
	o.Metadata = map[string]ModelMetadata{"User": {Localization: &ModelLocalization{ID: "employee", Language: "en", DiscoverFields: true}}}
	if err := Generate(o); err != nil {
		t.Fatal(err)
	}
	if err := Check(o); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(dir, "inventory_test.go"), `package models
import("testing";"github.com/gomnium/gomnium/locale";"github.com/gomnium/gomnium/orm")
func TestInventory(t *testing.T){m:=&locale.Metadata{};if e:=m.Register(LocalizationDescriptors()...);e!=nil{t.Fatal(e)};if len(m.Descriptors())!=4{t.Fatal(m.Descriptors())};for _,d:=range m.Descriptors(){if d.Public{t.Fatal("automatic publication")}};var model User;seen:=false;for _,f:=range model.ORMMetadata().Fields{if f.ID=="salary"{seen=f.Exposure==orm.Protected};if f.ID=="private"||f.ID=="secret"{t.Fatal(f)}};if !seen{t.Fatal("missing protected metadata")};value,e:=model.ORMDecode("salary",[]byte("123"));if e!=nil||value!=123{t.Fatal(value,e)};if _,e=model.ORMDecode("private",[]byte("123"));e==nil{t.Fatal("private decoding exposed")}}`)
	cmd := exec.Command("go", "test", "-mod=readonly", "-buildvcs=false", ".")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated inventory: %s: %v", out, err)
	}
	if err := os.Remove(filepath.Join(dir, "inventory_test.go")); err != nil {
		t.Fatal(err)
	}
}
