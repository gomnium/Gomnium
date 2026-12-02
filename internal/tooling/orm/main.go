// Command orm generates the checked-in example graph from authoritative structs.
package main

import (
	"flag"
	"github.com/gomnium/gomnium/orm/generate"
	"log"
)

func main() {
	source := flag.String("source", "orm/internal/testing/models", "model Go file or package directory")
	schema := flag.String("schema", "orm/internal/testing/models/schema", "generated Ent schema directory")
	target := flag.String("ent", "orm/internal/testing/models/ent", "generated Ent client directory")
	pkg := flag.String("package", "github.com/gomnium/gomnium/orm/internal/testing/models/ent", "generated Ent import path")
	output := flag.String("output", "orm/internal/testing/models/orm_gen.go", "generated facade file")
	check := flag.Bool("check", false, "verify existing generated files without rewriting them")
	flag.Parse()
	run := generate.Generate
	if *check {
		run = generate.Check
	}
	if err := run(generate.Options{Source: *source, SchemaTarget: *schema, EntTarget: *target, EntPackage: *pkg, Output: *output}); err != nil {
		log.Fatal(err)
	}
}
