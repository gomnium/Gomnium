// Package orm persists the optional queue with generated Gomnium ORM models.
// PostgreSQL is explicit; application pools are borrowed, never closed. Imports
// perform no I/O. Migrations and workers must be started by the application.
package orm

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/gomnium/gomnium/mailer"
	"github.com/gomnium/gomnium/mailer/queue"
	"github.com/gomnium/gomnium/mailer/queue/orm/models"
	native "github.com/gomnium/gomnium/mailer/queue/orm/models/ent"
	"github.com/gomnium/gomnium/mailer/queue/orm/models/ent/job"
	query "github.com/gomnium/gomnium/orm"
	"github.com/google/uuid"
)

type Options struct {
	DB              *sql.DB
	Dialect         string
	MaxPayloadBytes int // encoded MIME, default 2 MiB, maximum queue.MaxPayloadBytes
}
type Store struct {
	client          *models.Client
	maxPayloadBytes int
}

var _ queue.Store = (*Store)(nil)

func New(o Options) (*Store, error) {
	if o.DB == nil || o.Dialect != "postgres" {
		return nil, queue.ErrInvalid
	}
	if o.MaxPayloadBytes == 0 {
		o.MaxPayloadBytes = queue.DefaultMaxPayloadBytes
	}
	if o.MaxPayloadBytes < 1 || o.MaxPayloadBytes > queue.MaxPayloadBytes {
		return nil, queue.ErrInvalid
	}
	c, e := models.NewClient(o.DB, o.Dialect)
	if e != nil {
		return nil, queue.ErrInvalid
	}
	return &Store{client: c, maxPayloadBytes: o.MaxPayloadBytes}, nil
}
func safe(e error) error {
	if e == nil {
		return nil
	}
	for _, target := range []error{queue.ErrInvalid, queue.ErrConflict, queue.ErrNotFound, context.Canceled, context.DeadlineExceeded} {
		if errors.Is(e, target) {
			return target
		}
	}
	if errors.Is(e, query.ErrNotFound) || native.IsNotFound(e) {
		return queue.ErrNotFound
	}
	return queue.ErrUnavailable
}
func id(v string) (uuid.UUID, error) {
	u, e := uuid.Parse(v)
	if e != nil || u == uuid.Nil || u.String() != v {
		return uuid.Nil, queue.ErrInvalid
	}
	return u, nil
}
func validHash(s string) bool {
	b, e := hex.DecodeString(s)
	return e == nil && len(b) == 32 && hex.EncodeToString(b) == s
}
func (s *Store) valid(ctx context.Context) bool { return s != nil && s.client != nil && ctx != nil }
func status(j models.Job) queue.Status {
	return queue.Status{ID: j.ID.String(), MessageID: j.MessageID, State: queue.State(j.State), CreatedAt: j.CreatedAt, LastAttemptAt: j.LastAttemptAt, NextAttemptAt: j.NextAttemptAt, AcceptedAt: j.AcceptedAt, Attempts: j.Attempts, Failure: mailer.FailureKind(j.Failure)}
}
func (s *Store) Enqueue(ctx context.Context, r queue.Record) (queue.Status, error) {
	if !s.valid(ctx) || !validHash(r.Hash) || r.Key != "" && !validHash(r.Key) {
		return queue.Status{}, queue.ErrInvalid
	}
	if e := s.delivery(r.Delivery); e != nil {
		return queue.Status{}, e
	}
	// Encoder writes into a string builder: avoid Marshal's returned byte copy
	// followed by another full byte-to-string copy for large durable payloads.
	var payload strings.Builder
	if e := json.NewEncoder(&payload).Encode(r.Delivery); e != nil {
		return queue.Status{}, queue.ErrInvalid
	}
	if payload.Len() > s.storedLimit() {
		return queue.Status{}, mailer.ErrLimit
	}
	j := models.Job{ID: uuid.New(), PayloadHash: r.Hash, Payload: payload.String(), MessageID: r.Delivery.MessageID, State: string(queue.Pending), CreatedAt: time.Now().UTC()}
	if r.Key != "" {
		j.IdempotencyKey = &r.Key
	}
	if e := j.Create(ctx, s.client); e != nil {
		if r.Key == "" || !native.IsConstraintError(e) {
			return queue.Status{}, safe(e)
		}
		old, err := s.client.QueryJob().Where(query.Eq("IdempotencyKey", r.Key)).Select("ID", "PayloadHash", "MessageID", "State", "CreatedAt", "LastAttemptAt", "NextAttemptAt", "AcceptedAt", "Attempts", "Failure").First(ctx)
		if err != nil {
			return queue.Status{}, safe(err)
		}
		if old.PayloadHash != r.Hash {
			return queue.Status{}, queue.ErrConflict
		}
		return status(old), nil
	}
	return status(j), nil
}

var inspection = []string{"ID", "MessageID", "State", "CreatedAt", "LastAttemptAt", "NextAttemptAt", "AcceptedAt", "Attempts", "Failure"}

func (s *Store) Status(ctx context.Context, value string) (queue.Status, error) {
	if !s.valid(ctx) {
		return queue.Status{}, queue.ErrInvalid
	}
	u, e := id(value)
	if e != nil {
		return queue.Status{}, e
	}
	j, e := s.client.QueryJob().Where(query.Eq("ID", u)).Select(inspection...).First(ctx)
	return status(j), safe(e)
}

// transaction wraps native Ent. No SMTP I/O may occur inside its callback.
func (s *Store) transaction(ctx context.Context, fn func(*models.Tx) error) error {
	if !s.valid(ctx) {
		return queue.ErrInvalid
	}
	tx, e := s.client.Begin(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if e != nil {
		return safe(e)
	}
	defer func() { _ = tx.Rollback() }()
	if e = fn(tx); e != nil {
		return safe(e)
	}
	return safe(tx.Commit())
}

// clock is the sole SQL escape hatch: database time makes lease ownership
// independent of worker host clock skew. All entity persistence uses the facade;
// native Ent owns row locking and the same actual transaction.
func clock(ctx context.Context, tx *models.Tx) (time.Time, error) {
	rows, e := tx.QueryContext(ctx, `SELECT clock_timestamp()`)
	if e != nil {
		return time.Time{}, e
	}
	defer rows.Close()
	var now time.Time
	if !rows.Next() {
		if e = rows.Err(); e == nil {
			e = queue.ErrUnavailable
		}
		return now, e
	}
	if e = rows.Scan(&now); e != nil {
		return now, e
	}
	return now, rows.Err()
}
func locked(ctx context.Context, tx *models.Tx, u uuid.UUID) (models.Job, error) {
	if _, e := tx.Job.Query().Where(job.IDEQ(u)).Select(job.FieldID).ForUpdate().Only(ctx); e != nil {
		return models.Job{}, e
	}
	return tx.Client().QueryJob().Where(query.Eq("ID", u)).First(ctx)
}
func terminal(j *models.Job, state queue.State) {
	j.State = string(state)
	j.Payload = ""
	j.LeaseToken = ""
	j.LeaseUntil = nil
	j.NextAttemptAt = nil
}
func (s *Store) Cancel(ctx context.Context, value string) error {
	u, e := id(value)
	if e != nil {
		return e
	}
	return s.transaction(ctx, func(tx *models.Tx) error {
		j, e := locked(ctx, tx, u)
		if e != nil {
			return e
		}
		if queue.State(j.State) == queue.Cancelled {
			return nil
		}
		if j.State != string(queue.Pending) && j.State != string(queue.RetryScheduled) {
			return queue.ErrConflict
		}
		terminal(&j, queue.Cancelled)
		return j.Update(ctx, tx.Client())
	})
}
func (s *Store) Delete(ctx context.Context, value string) error {
	u, e := id(value)
	if e != nil {
		return e
	}
	return s.transaction(ctx, func(tx *models.Tx) error {
		j, e := locked(ctx, tx, u)
		if e != nil {
			return e
		}
		if j.State != string(queue.Accepted) && j.State != string(queue.Failed) && j.State != string(queue.Cancelled) {
			return queue.ErrConflict
		}
		return j.Delete(ctx, tx.Client())
	})
}
func (s *Store) Claim(ctx context.Context, lease time.Duration, maxAttempts int) (*queue.Claim, error) {
	if lease < 5*time.Second || lease > 24*time.Hour || maxAttempts < 1 || maxAttempts > 100 {
		return nil, queue.ErrInvalid
	}
	var result *queue.Claim
	e := s.transaction(ctx, func(tx *models.Tx) error {
		now, e := clock(ctx, tx)
		if e != nil {
			return e
		}
		row, e := tx.Job.Query().Where(job.Or(job.StateEQ(string(queue.Pending)), job.And(job.StateEQ(string(queue.RetryScheduled)), job.NextAttemptAtLTE(now)), job.And(job.StateEQ(string(queue.Processing)), job.LeaseUntilLTE(now)))).Order(native.Asc(job.FieldCreatedAt), native.Asc(job.FieldID)).Select(job.FieldID).ForUpdate(entsql.WithLockAction(entsql.SkipLocked)).First(ctx)
		if native.IsNotFound(e) {
			return nil
		}
		if e != nil {
			return e
		}
		j, e := tx.Client().QueryJob().Where(query.Eq("ID", row.ID)).First(ctx)
		if e != nil {
			return e
		}
		if j.Attempts >= maxAttempts {
			terminal(&j, queue.Failed)
			j.Failure = string(mailer.Uncertain)
			return j.Update(ctx, tx.Client())
		}
		var d mailer.Delivery
		if len(j.Payload) > s.storedLimit() || json.Unmarshal([]byte(j.Payload), &d) != nil || s.delivery(d) != nil || d.MessageID != j.MessageID {
			terminal(&j, queue.Failed)
			j.Failure = string(mailer.Permanent)
			return j.Update(ctx, tx.Client())
		}
		until := now.Add(lease)
		j.State = string(queue.Processing)
		j.Attempts++
		j.LastAttemptAt = &now
		j.NextAttemptAt = nil
		j.LeaseUntil = &until
		j.LeaseToken = uuid.NewString()
		j.Failure = ""
		if e = j.Update(ctx, tx.Client()); e != nil {
			return e
		}
		result = &queue.Claim{Status: status(j), Delivery: d, Token: j.LeaseToken, Expiry: until}
		return nil
	})
	if e != nil {
		return nil, e
	}
	return result, nil
}
func (s *Store) Finish(ctx context.Context, c queue.Claim, out queue.Outcome) error {
	u, e := id(c.Status.ID)
	if e != nil {
		return e
	}
	if _, e = id(c.Token); e != nil {
		return e
	}
	if out.State != queue.Accepted && out.State != queue.RetryScheduled && out.State != queue.Failed || out.Delay < 0 || out.Delay > 30*24*time.Hour || out.State == queue.RetryScheduled && out.Delay == 0 {
		return queue.ErrInvalid
	}
	switch out.Failure {
	case "", mailer.Transient, mailer.Permanent, mailer.Uncertain, mailer.Authentication, mailer.Security:
	default:
		return queue.ErrInvalid
	}
	return s.transaction(ctx, func(tx *models.Tx) error {
		j, e := locked(ctx, tx, u)
		if e != nil {
			return e
		}
		now, e := clock(ctx, tx)
		if e != nil {
			return e
		}
		if j.State != string(queue.Processing) || j.LeaseToken != c.Token || j.LeaseUntil == nil || !j.LeaseUntil.After(now) {
			return queue.ErrConflict
		}
		j.State = string(out.State)
		j.Failure = string(out.Failure)
		j.LeaseToken = ""
		j.LeaseUntil = nil
		if out.State == queue.RetryScheduled {
			next := now.Add(out.Delay)
			j.NextAttemptAt = &next
		} else {
			terminal(&j, out.State)
			if out.State == queue.Accepted {
				j.AcceptedAt = &now
				j.Failure = ""
			}
		}
		return j.Update(ctx, tx.Client())
	})
}

// The JSON bound includes Data base64 plus bounded envelope/escaping headroom.
// Check it before decoding; malformed rows cannot allocate arbitrary buffers.
func (s *Store) storedLimit() int {
	return base64.StdEncoding.EncodedLen(s.maxPayloadBytes) + (1 << 20)
}
func (s *Store) delivery(d mailer.Delivery) error {
	if len(d.Data) > s.maxPayloadBytes {
		return mailer.ErrLimit
	}
	if len(d.Data) == 0 || !safeField(d.From, 1024) || !safeField(d.MessageID, 320) || len(d.Recipients) == 0 || len(d.Recipients) > 100 {
		return queue.ErrInvalid
	}
	for _, r := range d.Recipients {
		if !safeField(r, 1024) {
			return queue.ErrInvalid
		}
	}
	return nil
}
func safeField(s string, max int) bool {
	return len(s) > 0 && len(s) <= max && utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl)
}
