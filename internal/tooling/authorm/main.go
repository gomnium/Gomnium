// Command authorm generates the Auth ORM store models without changing Atlas history.
package main

import (
	"flag"
	"github.com/gomnium/gomnium/orm/generate"
	"log"
)

func main() {
	check := flag.Bool("check", false, "verify Auth ORM generated graph")
	flag.Parse()
	run := generate.Generate
	if *check {
		run = generate.Check
	}
	const base = "models"
	if err := run(generate.Options{Source: base, SchemaTarget: base + "/schema", EntTarget: base + "/ent", EntPackage: "github.com/gomnium/gomnium/auth/store/orm/" + base + "/ent", Output: base + "/orm_gen.go", Upsert: true, Metadata: metadata()}); err != nil {
		log.Fatal(err)
	}
}
func metadata() map[string]generate.ModelMetadata {
	return map[string]generate.ModelMetadata{
		"User": {Checks: map[string]string{
			"gomnium_auth_users_status_check":          `status IN ('enabled','disabled')`,
			"gomnium_auth_users_display_name_check":    `octet_length(display_name) <= 2048`,
			"gomnium_auth_users_contact_email_check":   `octet_length(contact_email) <= 254`,
			"gomnium_auth_users_session_version_check": `session_version > 0`,
		}, Fields: map[string]generate.FieldMetadata{
			"Status":       {PostgresType: generate.PostgresText},
			"DisplayName":  {PostgresType: generate.PostgresText},
			"ContactEmail": {PostgresType: generate.PostgresText},
			"CreatedAt":    {PostgresType: generate.PostgresTimestampTZ, Default: generate.ClockTimestamp},
			"UpdatedAt":    {PostgresType: generate.PostgresTimestampTZ, Default: generate.ClockTimestamp},
			"DisabledAt":   {PostgresType: generate.PostgresTimestampTZ},
		},
			ForeignKeys: map[string]string{"Identities": "gomnium_auth_identities_user_id_fkey", "Credential": "gomnium_auth_local_credentials_user_id_fkey"},
		},
		"Identity": {Checks: map[string]string{
			"gomnium_auth_identities_provider_check":                `provider ~ '^[a-z0-9][a-z0-9._-]*$' AND octet_length(provider) <= 64`,
			"gomnium_auth_identities_issuer_check":                  `octet_length(issuer) BETWEEN 1 AND 2048`,
			"gomnium_auth_identities_subject_check":                 `octet_length(subject) BETWEEN 1 AND 512`,
			"gomnium_auth_identities_revision_check":                `revision > 0`,
			"gomnium_auth_identities_provider_email_check":          `octet_length(provider_email) <= 254`,
			"gomnium_auth_identities_provider_email_verified_check": `NOT provider_email_verified OR provider_email <> ''`,
			"gomnium_auth_identities_display_name_check":            `octet_length(display_name) <= 2048`,
			"gomnium_auth_identities_check":                         `provider <> 'local' OR (issuer = 'local' AND subject = user_id::text)`,
		}, Fields: map[string]generate.FieldMetadata{
			"Provider":            {PostgresType: generate.PostgresText},
			"Issuer":              {PostgresType: generate.PostgresText},
			"Subject":             {PostgresType: generate.PostgresText},
			"ProviderEmail":       {PostgresType: generate.PostgresText},
			"DisplayName":         {PostgresType: generate.PostgresText},
			"LinkedAt":            {PostgresType: generate.PostgresTimestampTZ, Default: generate.ClockTimestamp},
			"LastAuthenticatedAt": {PostgresType: generate.PostgresTimestampTZ},
		},
			Indexes: []generate.IndexMetadata{{Name: "gomnium_auth_identities_owner", Fields: []string{"UserID"}, Where: "active"}},
		},
		"Credential": {Checks: map[string]string{
			"gomnium_auth_local_credentials_login_identifier_check": `octet_length(login_identifier) BETWEEN 1 AND 512`,
			"gomnium_auth_local_credentials_password_hash_check":    `octet_length(password_hash) BETWEEN 1 AND 512`,
		}, Fields: map[string]generate.FieldMetadata{
			"LoginIdentifier":   {PostgresType: generate.PostgresText},
			"PasswordHash":      {PostgresType: generate.PostgresText},
			"PasswordUpdatedAt": {PostgresType: generate.PostgresTimestampTZ, Default: generate.ClockTimestamp},
			"CreatedAt":         {PostgresType: generate.PostgresTimestampTZ, Default: generate.ClockTimestamp},
			"UpdatedAt":         {PostgresType: generate.PostgresTimestampTZ, Default: generate.ClockTimestamp},
		},
		},
	}
}
