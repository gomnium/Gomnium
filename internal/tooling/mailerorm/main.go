// Command mailerorm compiles the optional Mailer queue graph.
package main

import (
	"flag"
	"github.com/gomnium/gomnium/orm/generate"
	"log"
)

func main() {
	check := flag.Bool("check", false, "check generated Mailer queue graph")
	flag.Parse()
	run := generate.Generate
	if *check {
		run = generate.Check
	}
	text := generate.FieldMetadata{PostgresType: generate.PostgresText}
	stamp := generate.FieldMetadata{PostgresType: generate.PostgresTimestampTZ}
	if e := run(generate.Options{Source: "models", SchemaTarget: "models/schema", EntTarget: "models/ent", EntPackage: "github.com/gomnium/gomnium/mailer/queue/orm/models/ent", Output: "models/orm_gen.go", Metadata: map[string]generate.ModelMetadata{"Job": {
		Fields: map[string]generate.FieldMetadata{"Payload": text, "PayloadHash": text, "IdempotencyKey": text, "MessageID": text, "State": text, "Failure": text, "LeaseToken": text, "CreatedAt": stamp, "LastAttemptAt": stamp, "NextAttemptAt": stamp, "AcceptedAt": stamp, "LeaseUntil": stamp},
		Checks: map[string]string{
			"gomnium_mailer_payload_bound":    `octet_length(payload) <= 47185920`,
			"gomnium_mailer_attempts":         `attempts BETWEEN 0 AND 100`,
			"gomnium_mailer_state":            `state IN ('pending','processing','retry_scheduled','accepted','failed','cancelled')`,
			"gomnium_mailer_lease":            `(state = 'processing') = (lease_until IS NOT NULL AND lease_token <> '')`,
			"gomnium_mailer_terminal_payload": `state NOT IN ('accepted','failed','cancelled') OR payload = ''`,
			"gomnium_mailer_accepted":         `(state = 'accepted') = (accepted_at IS NOT NULL)`,
			"gomnium_mailer_hash":             `payload_hash ~ '^[0-9a-f]{64}$'`,
			"gomnium_mailer_key":              `idempotency_key IS NULL OR idempotency_key ~ '^[0-9a-f]{64}$'`,
		}, Indexes: []generate.IndexMetadata{{Name: "gomnium_mailer_due", Fields: []string{"State", "NextAttemptAt", "LeaseUntil", "CreatedAt"}}},
	}}}); e != nil {
		log.Fatal(e)
	}
}
