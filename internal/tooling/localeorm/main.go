// Command localeorm compiles Locale declarations through Gomnium's ORM compiler.
package main

import (
	"flag"
	"github.com/gomnium/gomnium/orm/generate"
	"log"
)

func main() {
	check := flag.Bool("check", false, "check generated Locale graph")
	flag.Parse()
	run := generate.Generate
	if *check {
		run = generate.Check
	}
	if e := run(generate.Options{Source: "models", SchemaTarget: "models/schema", EntTarget: "models/ent", EntPackage: "github.com/gomnium/gomnium/locale/store/orm/models/ent", Output: "models/orm_gen.go", Metadata: metadata()}); e != nil {
		log.Fatal(e)
	}
}
func metadata() map[string]generate.ModelMetadata {
	text := generate.FieldMetadata{PostgresType: generate.PostgresText}
	clock := generate.FieldMetadata{PostgresType: generate.PostgresTimestampTZ, Default: generate.ClockTimestamp}
	return map[string]generate.ModelMetadata{
		"Language": {
			Fields: map[string]generate.FieldMetadata{"Tag": text, "Name": text},
			Checks: map[string]string{
				"gomnium_locale_tag_check":        `octet_length(tag) BETWEEN 1 AND 64`,
				"gomnium_locale_name_check":       `octet_length(name) BETWEEN 1 AND 256`,
				"gomnium_locale_default_enabled":  `NOT is_default OR enabled`,
				"gomnium_locale_no_self_fallback": `fallback_id IS NULL OR fallback_id <> id`,
			},
			Indexes:     []generate.IndexMetadata{{Name: "gomnium_locale_one_default", Fields: []string{"IsDefault"}, Unique: true, Where: "is_default"}},
			ForeignKeys: map[string]string{"Dependents": "gomnium_locale_fallback_fkey", "Messages": "gomnium_locale_source_language_fkey", "Translations": "gomnium_locale_translation_language_fkey"},
		},
		"Message": {
			Fields: map[string]generate.FieldMetadata{"Key": text, "Definition": text, "Revision": text},
			Checks: map[string]string{
				"gomnium_locale_key_check":        `octet_length(key) BETWEEN 1 AND 240`,
				"gomnium_locale_definition_check": `octet_length(definition) <= 65536`,
				"gomnium_locale_revision_check":   `revision ~ '^[0-9a-f]{64}$'`,
			},
			ForeignKeys: map[string]string{"Translations": "gomnium_locale_translation_message_fkey"},
		},
		"Translation": {
			Fields: map[string]generate.FieldMetadata{"Payload": text, "Status": text, "SourceRevision": text, "UpdatedAt": clock},
			Checks: map[string]string{
				"gomnium_locale_payload_check":         `octet_length(payload) <= 131072`,
				"gomnium_locale_status_check":          `status IN ('draft','reviewed','published')`,
				"gomnium_locale_source_revision_check": `source_revision ~ '^[0-9a-f]{64}$'`,
			},
			ForeignKeys: map[string]string{"History": "gomnium_locale_history_translation_fkey"},
		},
		"TranslationRevision": {Fields: map[string]generate.FieldMetadata{"Payload": text, "Action": text, "Actor": text, "ModifiedAt": clock}, Checks: map[string]string{"gomnium_locale_history_payload_check": `octet_length(payload) <= 131072`, "gomnium_locale_history_action_check": `action IN ('edit','reviewed','published','machine')`, "gomnium_locale_history_actor_check": `octet_length(actor) BETWEEN 1 AND 256`}},
		"CatalogState":        {Checks: map[string]string{"gomnium_locale_state_singleton": `id = 1`, "gomnium_locale_version_check": `version >= 0`}},
	}
}
