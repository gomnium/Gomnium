package generate

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"text/template"
)

func input(t *testing.T, source string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "models.go")
	if err := os.WriteFile(p, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	return p
}
func declaration(body string) string {
	return "package models\nimport (\"github.com/gomnium/gomnium/orm\";\"time\";\"github.com/google/uuid\")\ntype User struct { orm.Model; ID int; " + body + "\n}"
}
func TestInvalidDeclarations(t *testing.T) {
	cases := []string{
		"not go", "package p", "package p; type X int", declaration("name string"), declaration("Name,Email string"), declaration("Name map[string]any"),
		declaration("Name string `orm:\"unknown\"`"), declaration("Name string `orm:\"unique;unique\"`"), declaration("Name string `orm:\"readonly;writeonly\"`"),
		declaration("Name string `orm:\"min:1\"`"), declaration("Age int `orm:\"minlen:1\"`"), declaration("Name string `orm:\"minlen:-1\"`"), declaration("Name string `orm:\"maxlen:x\"`"), declaration("Age int `orm:\"max:foo\"`"),
		declaration("Name string `orm:\"column:unsafe name\"`"), declaration("Name string `orm:\"table:users\"`"), declaration("Name string `orm:\"required:yes\"`"), declaration("DeletedAt time.Time `orm:\"softdelete\"`"),
		declaration("DeletedAt *time.Time `orm:\"softdelete;readonly\"`"), declaration("DeletedAt *time.Time `orm:\"softdelete\"`;Other *time.Time `orm:\"softdelete\"`"), declaration("Name *string `orm:\"default:x\"`"),
		declaration("Name *string `orm:\"required\"`"), declaration("Payload *[]byte"), declaration("Name string `orm:\"column:id\"`"), declaration("Name string `orm:\"index:bad name\"`"), declaration("Name string `orm:\"index:same\"`;Email string `orm:\"unique:same\"`"),
		strings.Replace(declaration(""), "ID int", "ID string", 1), strings.Replace(declaration(""), "ID int", "ID int `orm:\"unique\"`", 1), strings.Replace(declaration(""), "ID int", "", 1),
		strings.Replace(declaration(""), "type User", "type user", 1), strings.Replace(declaration(""), "orm.Model;", "orm.Model `orm:\"readonly\"`;", 1), strings.Replace(declaration(""), "orm.Model;", "orm.Model `orm:\"table:bad name\"`;", 1),
		declaration("Orders []User `orm:\"relation:hasMany;ref:Orders\"`"), declaration("Orders []*User `orm:\"relation:bad;ref:Orders\"`"), declaration("Orders []*User `orm:\"relation:hasMany;ref:Orders;unique\"`"),
		declaration("Other *Missing `orm:\"relation:belongsTo;ref:Users;fk:OtherID\"`"), declaration("Other *User `orm:\"relation:belongsTo;ref:Users;fk:OtherID\"`"),
		declaration("Parents []*User `orm:\"relation:manyToMany;ref:Children\"`;Children []*User `orm:\"relation:manyToMany;ref:Wrong\"`"),
		declaration("Parents []*User `orm:\"relation:manyToMany;ref:Children;join:invalid name\"`;Children []*User `orm:\"relation:manyToMany;ref:Parents\"`"),
		declaration("Other *User `orm:\"relation:belongsTo;ref:Inverse;fk:OtherID\"`;Inverse *User `orm:\"relation:hasOne;ref:Other\"`"),
		declaration("Other *User `orm:\"relation:hasOne;ref:Inverse\"`;Inverse *User `orm:\"relation:hasOne;ref:Other\"`"),
		declaration("Other *User `orm:\"relation:belongsTo;ref:Inverse;fk:ID\"`;Inverse *User `orm:\"relation:belongsTo;ref:Other;fk:ID\"`"),
		declaration("Other []*User `orm:\"relation:manyToMany;ref:Inverse\"`;Inverse *User `orm:\"relation:belongsTo;ref:Other;fk:ID\"`"),
	}
	for i, s := range cases {
		if _, err := parse(input(t, s)); err == nil {
			t.Fatalf("case %d accepted: %s", i, s)
		}
	}
	if _, err := parse("missing.go"); err == nil {
		t.Fatal("missing source")
	}
	if _, err := tags("invalid literal"); err == nil {
		t.Fatal("invalid tag literal")
	}
}
func TestScalarGeneration(t *testing.T) {
	body := []string{
		`Name string ` + "`orm:\"required;minlen:1;maxlen:12;default:Joe;column:full_name;unique\"`",
		`Age int ` + "`orm:\"min:0;max:99;default:3;immutable;index:age_pair\"`",
		`Score int64 ` + "`orm:\"default:5;index:age_pair\"`",
		`Uint uint ` + "`orm:\"default:6\"`", `Float float32 ` + "`orm:\"default:1.2\"`", `Active bool ` + "`orm:\"default:false\"`",
		`CreatedAt time.Time ` + "`orm:\"default:now;readonly\"`", `Token uuid.UUID ` + "`orm:\"default:new\"`",
		`Password string ` + "`orm:\"writeonly\"`", `Nick *string`, `Payload []byte`, `Local int ` + "`orm:\"-\"`",
		`FirstName string ` + "`orm:\"unique:pair\"`", `Second string ` + "`orm:\"unique:pair\"`",
	}
	g, err := parse(input(t, declaration(strings.Join(body, ";\n"))))
	if err != nil {
		t.Fatal(err)
	}
	g.EntPackage = "example.test/models/ent"
	for _, fn := range []func() ([]byte, error){g.schema, g.facade} {
		data, err := fn()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(string(data), "// Code generated") {
			t.Fatal("missing generated header")
		}
	}
	for _, f := range g.Models[0].Fields {
		if f.Name == "Local" {
			t.Fatal("excluded field persisted")
		}
	}
	for _, typ := range []string{"int8", "int16", "int32", "uint8", "uint16", "uint32", "uint64", "float64", "*int", "*time.Time", "*uuid.UUID"} {
		g, e := parse(input(t, declaration("Value "+typ)))
		if e != nil {
			t.Fatal(e)
		}
		if _, e = g.schema(); e != nil {
			t.Fatal(e)
		}
		if _, e = g.facade(); e != nil {
			t.Fatal(e)
		}
	}
	for _, s := range []string{`Name bool ` + "`orm:\"default:no\"`", `When time.Time ` + "`orm:\"default:today\"`", `Key uuid.UUID ` + "`orm:\"default:bad\"`", `Age int ` + "`orm:\"default:abc\"`", `Age uint ` + "`orm:\"default:-1\"`", `Age float64 ` + "`orm:\"default:abc\"`", `Data []byte ` + "`orm:\"default:abc\"`"} {
		g, e := parse(input(t, declaration(s)))
		if e != nil {
			t.Fatal(e)
		}
		if _, e = g.schema(); e == nil {
			t.Fatal("invalid default accepted", s)
		}
	}
}
func TestReproducibleRealEntGeneration(t *testing.T) {
	dir, err := os.MkdirTemp(".", ".gentest-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "models.go")
	src := strings.Replace(declaration("Name string; When time.Time; ParentID *uuid.UUID; Parent *User `orm:\"relation:belongsTo;ref:Children;fk:ParentID\"`; Children []*User `orm:\"relation:hasMany;ref:Parent\"`"), "ID int", "ID uuid.UUID `orm:\"default:new\"`", 1)
	if err = os.WriteFile(path, []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	pkg := "github.com/gomnium/gomnium/orm/generate/" + filepath.Base(dir) + "/ent"
	o := Options{Source: path, SchemaTarget: filepath.Join(dir, "schema"), EntTarget: filepath.Join(dir, "ent"), EntPackage: pkg, Output: filepath.Join(dir, "orm_gen.go")}
	if err = Generate(o); err != nil {
		t.Fatal(err)
	}
	if err = Check(o); err != nil {
		t.Fatal(err)
	}
	first, err := os.ReadFile(o.Output)
	if err != nil {
		t.Fatal(err)
	}
	if err = Generate(o); err != nil {
		t.Fatal(err)
	}
	again, _ := os.ReadFile(o.Output)
	if string(first) != string(again) {
		t.Fatal("nonreproducible generation")
	}
	cmd := exec.Command("go", "test", "./...")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated UUID graph does not compile: %v\n%s", err, out)
	}
	for _, path := range []string{o.Output, filepath.Join(o.SchemaTarget, "models.go"), filepath.Join(o.EntTarget, "client.go")} {
		original, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(path, append(original, []byte("\n// stale\n")...), 0600); e != nil {
			t.Fatal(e)
		}
		if Check(o) == nil {
			t.Fatal("stale generated content accepted")
		}
		if e = os.WriteFile(path, original, 0600); e != nil {
			t.Fatal(e)
		}
	}
	extra := filepath.Join(o.EntTarget, "stale.go")
	if err = os.WriteFile(extra, []byte("// Code generated\npackage ent"), 0600); err != nil {
		t.Fatal(err)
	}
	if Check(o) == nil {
		t.Fatal("extra generated file accepted")
	}
	if err = os.Remove(extra); err != nil {
		t.Fatal(err)
	}
	if _, err = goFiles(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("missing tree accepted")
	}
	if err = Generate(Options{}); err == nil {
		t.Fatal("empty options")
	}
	o.Source = "missing.go"
	if err = Generate(o); err == nil {
		t.Fatal("missing source")
	}
	if err = os.WriteFile(o.Output, []byte("package authored"), 0600); err != nil {
		t.Fatal(err)
	}
	if Check(o) == nil {
		t.Fatal("missing source accepted")
	}
	o.Source = path
	if err = Generate(o); err == nil {
		t.Fatal("overwrote authored file")
	}
}
func TestRenderingFailures(t *testing.T) {
	for _, source := range []string{"{{", "{{.Unknown}}", "not Go"} {
		if _, err := render("bad", source, graph{}, template.FuncMap{}); err == nil {
			t.Fatal("invalid template")
		}
	}
	if snake("UserID") != "user_id" || snake("HTTPCode") != "http_code" || identifier("") || identifier("1bad") || !identifier("good_1") {
		t.Fatal("identifier conversion")
	}
}

// Use the physical fixture root because the generator checks every ancestor.
func physicalTempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestTargetOwnership(t *testing.T) {
	dir := physicalTempDir(t)
	o := Options{Output: filepath.Join(dir, "out.go"), SchemaTarget: filepath.Join(dir, "schema"), EntTarget: filepath.Join(dir, "ent")}
	if err := checkTargets(o); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(o.EntTarget, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(o.EntTarget, "authored.go"), []byte("package ent"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkTargets(o); err == nil {
		t.Fatal("authored target accepted")
	}
	if err := os.Remove(filepath.Join(o.EntTarget, "authored.go")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "outside"), filepath.Join(o.EntTarget, "link")); err != nil {
		t.Fatal(err)
	}
	if err := checkTargets(o); err == nil {
		t.Fatal("symlink target accepted")
	}
	o.EntTarget = filepath.Join(o.EntTarget, "link")
	if err := checkTargets(o); err == nil {
		t.Fatal("symlink path accepted")
	}
}
