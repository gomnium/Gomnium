// Command gridorm compiles the private Grid proof through the shared ORM pipeline.
package main

import (
	"flag"
	"github.com/gomnium/gomnium/orm"
	"github.com/gomnium/gomnium/orm/generate"
	"log"
)

func main() {
	check := flag.Bool("check", false, "check generated artifacts")
	flag.Parse()
	o := generate.Options{Source: ".", SchemaTarget: "schema", EntTarget: "ent", EntPackage: "github.com/gomnium/gomnium/grid/internal/testing/models/ent", Output: "orm_gen.go", Metadata: map[string]generate.ModelMetadata{
		"NativeEmployee": {Localization: &generate.ModelLocalization{ID: "native_employee", Language: "en", Title: "Native employees", Public: true, DiscoverFields: true}, Fields: map[string]generate.FieldMetadata{
			"Description": {Type: orm.TypeText}, "Password": {Type: orm.TypePassword}, "Salary": {Precision: 12, Scale: 2}, "CreatedAt": {Type: orm.TypeDateTime}, "Status": {Type: orm.TypeEnum, Values: []string{"active", "archived"}, ValueLabelKeys: map[string]string{"active": "employees.status.active", "archived": "employees.status.archived"}}, "Skills": {Values: []string{"go", "sql", "python"}},
		}},
		"Employee": {Localization: &generate.ModelLocalization{ID: "employee", Language: "en", Title: "Employees", Public: true, DiscoverFields: true, Fields: map[string]generate.FieldLocalization{"FirstName": {ID: "first_name", Label: "First name", Public: true}, "Salary": {ID: "salary", Label: "Salary", Public: true}}}},
	}}
	var err error
	if *check {
		err = generate.Check(o)
	} else {
		err = generate.Generate(o)
	}
	if err != nil {
		log.Fatal(err)
	}
}
