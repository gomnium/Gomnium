// Command rbacorm compiles RBAC models through the shared Gomnium ORM generator.
package main

import (
	"flag"
	"github.com/gomnium/gomnium/orm/generate"
	"log"
)

func main() {
	check := flag.Bool("check", false, "verify generated RBAC graph")
	flag.Parse()
	run := generate.Generate
	if *check {
		run = generate.Check
	}
	if err := run(generate.Options{Source: "models", SchemaTarget: "models/schema", EntTarget: "models/ent", EntPackage: "github.com/gomnium/gomnium/auth/rbac/store/orm/models/ent", Output: "models/orm_gen.go", Metadata: metadata()}); err != nil {
		log.Fatal(err)
	}
}
func metadata() map[string]generate.ModelMetadata {
	text := generate.FieldMetadata{PostgresType: generate.PostgresText}
	clock := generate.FieldMetadata{PostgresType: generate.PostgresTimestampTZ, Default: generate.ClockTimestamp}
	return map[string]generate.ModelMetadata{
		"Role": {Fields: map[string]generate.FieldMetadata{"Key": text, "Name": text, "Description": text, "CreatedAt": clock, "UpdatedAt": clock}, Checks: map[string]string{
			"gomnium_rbac_role_key_check":         `key ~ '^[a-z][a-z0-9._-]{0,63}$'`,
			"gomnium_rbac_role_name_check":        `octet_length(name) BETWEEN 1 AND 256`,
			"gomnium_rbac_role_description_check": `octet_length(description) <= 2048`,
			"gomnium_rbac_role_parent_check":      `parent_id IS NULL OR parent_id <> id`,
		}, ForeignKeys: map[string]string{"Children": "gomnium_rbac_parent_fkey", "Grants": "gomnium_rbac_grant_role_fkey", "UserRoles": "gomnium_rbac_assignment_role_fkey"}},
		"Permission": {Fields: map[string]generate.FieldMetadata{"Key": text, "Description": text}, Checks: map[string]string{
			"gomnium_rbac_permission_key_check":         `key ~ '^[a-z][a-z0-9._-]{0,63}:[a-z][a-z0-9._-]{0,63}$'`,
			"gomnium_rbac_permission_description_check": `octet_length(description) <= 2048`,
		}, ForeignKeys: map[string]string{"Grants": "gomnium_rbac_grant_permission_fkey"}},
		"UserRole":   {Fields: map[string]generate.FieldMetadata{"CreatedAt": clock}, Indexes: []generate.IndexMetadata{{Name: "gomnium_rbac_assignment_role", Fields: []string{"RoleID"}}}},
		"PolicyLock": {Fields: map[string]generate.FieldMetadata{"ManagementKey": text}, Checks: map[string]string{"gomnium_rbac_policy_singleton_check": `id = 1`}},
	}
}
