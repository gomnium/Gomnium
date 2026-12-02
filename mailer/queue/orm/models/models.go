// Package models declares Mailer's authoritative, independent Gomnium ORM graph.
package models

import (
	"github.com/gomnium/gomnium/orm"
	"github.com/google/uuid"
	"time"
)

// Job's payload is erased at terminal transitions. Hash/key remain until Delete.
type Job struct {
	orm.Model      `orm:"schema:public;table:gomnium_mailer_jobs"`
	ID             uuid.UUID `orm:"immutable"`
	IdempotencyKey *string   `orm:"unique;immutable;collation:C"`
	PayloadHash    string    `orm:"immutable"`
	Payload        string    `orm:"sensitive" json:"-"`
	MessageID      string    `orm:"immutable"`
	State          string
	CreatedAt      time.Time
	LastAttemptAt  *time.Time
	NextAttemptAt  *time.Time
	AcceptedAt     *time.Time
	Attempts       int
	Failure        string
	LeaseToken     string
	LeaseUntil     *time.Time
}
