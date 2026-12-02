package orm

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gomnium/gomnium/mailer"
	"github.com/gomnium/gomnium/mailer/queue"
	"github.com/gomnium/gomnium/mailer/queue/orm/models"
	native "github.com/gomnium/gomnium/mailer/queue/orm/models/ent"
	"github.com/gomnium/gomnium/mailer/queue/orm/models/ent/job"
	query "github.com/gomnium/gomnium/orm"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func want(t *testing.T, e, target error) {
	t.Helper()
	if !errors.Is(e, target) {
		t.Fatalf("got %v want %v", e, target)
	}
}
func fixture(t *testing.T) (*Store, sqlmock.Sqlmock) {
	t.Helper()
	db, m, e := sqlmock.New()
	must(t, e)
	s, e := New(Options{DB: db, Dialect: "postgres"})
	must(t, e)
	t.Cleanup(func() {
		if e := m.ExpectationsWereMet(); e != nil {
			t.Error(e)
		}
		_ = db.Close()
	})
	return s, m
}

var now = time.Date(2026, 10, 31, 12, 0, 0, 0, time.UTC)

func payload() mailer.Delivery {
	return mailer.Delivery{From: "sender@example.com", Recipients: []string{"user@example.com"}, MessageID: "<stable@example.com>", Data: []byte("Subject: private\r\n\r\nprivate body")}
}
func row() models.Job {
	d := payload()
	b, _ := json.Marshal(d)
	return models.Job{ID: uuid.MustParse("11111111-1111-4111-8111-111111111111"), PayloadHash: strings.Repeat("a", 64), Payload: string(b), MessageID: d.MessageID, State: string(queue.Pending), CreatedAt: now, LeaseToken: ""}
}
func value(j models.Job, column string) driver.Value {
	switch column {
	case "id":
		return j.ID.String()
	case "idempotency_key":
		if j.IdempotencyKey != nil {
			return *j.IdempotencyKey
		}
		return nil
	case "payload_hash":
		return j.PayloadHash
	case "payload":
		return j.Payload
	case "message_id":
		return j.MessageID
	case "state":
		return j.State
	case "created_at":
		return j.CreatedAt
	case "last_attempt_at":
		if j.LastAttemptAt != nil {
			return *j.LastAttemptAt
		}
		return nil
	case "next_attempt_at":
		if j.NextAttemptAt != nil {
			return *j.NextAttemptAt
		}
		return nil
	case "accepted_at":
		if j.AcceptedAt != nil {
			return *j.AcceptedAt
		}
		return nil
	case "attempts":
		return int64(j.Attempts)
	case "failure":
		return j.Failure
	case "lease_token":
		return j.LeaseToken
	case "lease_until":
		if j.LeaseUntil != nil {
			return *j.LeaseUntil
		}
		return nil
	}
	panic(column)
}
func result(j models.Job, columns ...string) *sqlmock.Rows {
	if len(columns) == 0 {
		columns = job.Columns
	}
	values := []driver.Value{}
	for _, c := range columns {
		values = append(values, value(j, c))
	}
	return sqlmock.NewRows(columns).AddRow(values...)
}
func clockStep(m sqlmock.Sqlmock) {
	m.ExpectQuery(`SELECT clock_timestamp\(\)`).WillReturnRows(sqlmock.NewRows([]string{"clock_timestamp"}).AddRow(now))
}
func lockedStep(m sqlmock.Sqlmock, j models.Job) {
	m.ExpectQuery(`SELECT.*gomnium_mailer_jobs.*FOR UPDATE`).WillReturnRows(result(j, "id"))
	m.ExpectQuery(`SELECT.*gomnium_mailer_jobs`).WillReturnRows(result(j))
}
func updateStep(m sqlmock.Sqlmock, j models.Job) {
	m.ExpectExec(`UPDATE.*gomnium_mailer_jobs`).WillReturnResult(sqlmock.NewResult(0, 1))
	m.ExpectQuery(`SELECT.*gomnium_mailer_jobs`).WillReturnRows(result(j))
}
func processing() models.Job {
	j := row()
	j.State = string(queue.Processing)
	j.Attempts = 1
	j.LastAttemptAt = &now
	until := now.Add(2 * time.Minute)
	j.LeaseUntil = &until
	j.LeaseToken = "22222222-2222-4222-8222-222222222222"
	return j
}
func TestEnqueueStatusAndIdempotency(t *testing.T) {
	s, m := fixture(t)
	r := queue.Record{Hash: strings.Repeat("a", 64), Delivery: payload()}
	m.ExpectExec(`INSERT INTO.*gomnium_mailer_jobs`).WillReturnResult(sqlmock.NewResult(0, 1))
	st, e := s.Enqueue(t.Context(), r)
	must(t, e)
	if st.State != queue.Pending || st.Attempts != 0 || st.MessageID != r.Delivery.MessageID {
		t.Fatal(st)
	}
	j := row()
	m.ExpectQuery(`SELECT.*gomnium_mailer_jobs`).WillReturnRows(result(j, "id", "message_id", "state", "created_at", "last_attempt_at", "next_attempt_at", "accepted_at", "attempts", "failure"))
	got, e := s.Status(t.Context(), j.ID.String())
	must(t, e)
	if got.ID != j.ID.String() {
		t.Fatal(got)
	}
	for _, mismatch := range []bool{false, true} {
		r.Key = strings.Repeat("b", 64)
		m.ExpectExec(`INSERT INTO.*gomnium_mailer_jobs`).WillReturnError(&pgconn.PgError{Code: "23505", Message: "duplicate key value violates unique constraint"})
		old := j
		if mismatch {
			old.PayloadHash = strings.Repeat("c", 64)
		}
		m.ExpectQuery(`SELECT.*gomnium_mailer_jobs`).WillReturnRows(result(old, "id", "payload_hash", "message_id", "state", "created_at", "last_attempt_at", "next_attempt_at", "accepted_at", "attempts", "failure"))
		_, e = s.Enqueue(t.Context(), r)
		if mismatch {
			want(t, e, queue.ErrConflict)
		} else {
			must(t, e)
		}
	}
	r.Key = ""
	m.ExpectExec(`INSERT INTO.*gomnium_mailer_jobs`).WillReturnError(errors.New("private SMTP credentials"))
	_, e = s.Enqueue(t.Context(), r)
	want(t, e, queue.ErrUnavailable)
	r.Key = strings.Repeat("b", 64)
	m.ExpectExec(`INSERT INTO.*gomnium_mailer_jobs`).WillReturnError(&pgconn.PgError{Code: "23505", Message: "duplicate key value violates unique constraint"})
	m.ExpectQuery(`SELECT.*gomnium_mailer_jobs`).WillReturnError(errors.New("private"))
	_, e = s.Enqueue(t.Context(), r)
	want(t, e, queue.ErrUnavailable)
	m.ExpectQuery(`SELECT.*gomnium_mailer_jobs`).WillReturnRows(sqlmock.NewRows(job.Columns))
	_, e = s.Status(t.Context(), j.ID.String())
	want(t, e, queue.ErrNotFound)
}
func TestClaimSuccessRecoveryExhaustionAndInvalidPayload(t *testing.T) {
	for _, mode := range []string{"pending", "recovery", "exhausted", "corrupt", "oversized", "mismatched"} {
		t.Run(mode, func(t *testing.T) {
			s, m := fixture(t)
			j := row()
			switch mode {
			case "recovery":
				j = processing()
				past := now.Add(-time.Minute)
				j.LeaseUntil = &past
			case "exhausted":
				j = processing()
				j.Attempts = 5
			case "corrupt":
				j.Payload = "{"
			case "oversized":
				j.Payload = strings.Repeat("x", 3000001)
			case "mismatched":
				j.MessageID = "<other@example.com>"
			}
			m.ExpectBegin()
			clockStep(m)
			m.ExpectQuery(`SELECT.*gomnium_mailer_jobs.*FOR UPDATE SKIP LOCKED`).WillReturnRows(result(j, "id"))
			m.ExpectQuery(`SELECT.*gomnium_mailer_jobs`).WillReturnRows(result(j))
			next := j
			if mode == "pending" || mode == "recovery" {
				next.Attempts++
				next.State = string(queue.Processing)
				next.LeaseToken = processing().LeaseToken
				until := now.Add(2 * time.Minute)
				next.LeaseUntil = &until
			} else {
				next.State = string(queue.Failed)
				next.Payload = ""
			}
			updateStep(m, next)
			m.ExpectCommit()
			c, e := s.Claim(t.Context(), 2*time.Minute, 5)
			must(t, e)
			if mode == "pending" || mode == "recovery" {
				if c == nil || c.Status.Attempts != next.Attempts || c.Delivery.MessageID != j.MessageID || c.Expiry != now.Add(2*time.Minute) {
					t.Fatal(c)
				}
			} else if c != nil {
				t.Fatal("terminal payload sent")
			}
		})
	}
	s, m := fixture(t)
	m.ExpectBegin()
	clockStep(m)
	m.ExpectQuery(`SELECT.*FOR UPDATE SKIP LOCKED`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
	m.ExpectCommit()
	c, e := s.Claim(t.Context(), 2*time.Minute, 5)
	must(t, e)
	if c != nil {
		t.Fatal(c)
	}
}
func TestFinishLeaseFencingAndTerminalStates(t *testing.T) {
	for _, state := range []queue.State{queue.Accepted, queue.RetryScheduled, queue.Failed} {
		t.Run(string(state), func(t *testing.T) {
			s, m := fixture(t)
			j := processing()
			m.ExpectBegin()
			lockedStep(m, j)
			clockStep(m)
			next := j
			next.State = string(state)
			updateStep(m, next)
			m.ExpectCommit()
			must(t, s.Finish(t.Context(), queue.Claim{Status: queue.Status{ID: j.ID.String()}, Token: j.LeaseToken}, queue.Outcome{State: state, Failure: mailer.Transient, Delay: time.Minute}))
		})
	}
	for _, mode := range []string{"token", "state", "nil lease", "expired"} {
		t.Run(mode, func(t *testing.T) {
			s, m := fixture(t)
			j := processing()
			token := j.LeaseToken
			switch mode {
			case "token":
				token = uuid.NewString()
			case "state":
				j.State = string(queue.Accepted)
			case "nil lease":
				j.LeaseUntil = nil
			case "expired":
				j.LeaseUntil = &now
			}
			m.ExpectBegin()
			lockedStep(m, j)
			clockStep(m)
			m.ExpectRollback()
			want(t, s.Finish(t.Context(), queue.Claim{Status: queue.Status{ID: j.ID.String()}, Token: token}, queue.Outcome{State: queue.Accepted}), queue.ErrConflict)
		})
	}
}
func TestCancelAndDelete(t *testing.T) {
	for _, state := range []queue.State{queue.Pending, queue.RetryScheduled, queue.Cancelled, queue.Accepted, queue.Processing} {
		t.Run(string(state), func(t *testing.T) {
			s, m := fixture(t)
			j := row()
			j.State = string(state)
			m.ExpectBegin()
			lockedStep(m, j)
			if state == queue.Accepted || state == queue.Processing {
				m.ExpectRollback()
				want(t, s.Cancel(t.Context(), j.ID.String()), queue.ErrConflict)
			} else {
				if state != queue.Cancelled {
					terminal(&j, queue.Cancelled)
					updateStep(m, j)
				}
				m.ExpectCommit()
				must(t, s.Cancel(t.Context(), j.ID.String()))
			}
		})
	}
	for _, state := range []queue.State{queue.Accepted, queue.Failed, queue.Cancelled, queue.Pending} {
		t.Run("delete_"+string(state), func(t *testing.T) {
			s, m := fixture(t)
			j := row()
			j.State = string(state)
			m.ExpectBegin()
			lockedStep(m, j)
			if state == queue.Pending {
				m.ExpectRollback()
				want(t, s.Delete(t.Context(), j.ID.String()), queue.ErrConflict)
			} else {
				m.ExpectExec(`DELETE FROM.*gomnium_mailer_jobs`).WillReturnResult(sqlmock.NewResult(0, 1))
				m.ExpectCommit()
				must(t, s.Delete(t.Context(), j.ID.String()))
			}
		})
	}
}
func TestValidationSafeErrorsAndNil(t *testing.T) {
	s, _ := fixture(t)
	for _, o := range []Options{{}, {Dialect: "sqlite"}} {
		_, e := New(o)
		want(t, e, queue.ErrInvalid)
	}
	for _, v := range []string{"bad", uuid.Nil.String(), strings.ToUpper(row().ID.String() + "A")} {
		_, e := s.Status(t.Context(), v)
		want(t, e, queue.ErrInvalid)
		want(t, s.Cancel(t.Context(), v), queue.ErrInvalid)
		want(t, s.Delete(t.Context(), v), queue.ErrInvalid)
	}
	r := queue.Record{Hash: strings.Repeat("a", 64), Delivery: payload()}
	large := r
	large.Delivery.Data = make([]byte, (2<<20)+1)
	_, limitErr := s.Enqueue(t.Context(), large)
	want(t, limitErr, mailer.ErrLimit)
	for _, change := range []func(*queue.Record){func(r *queue.Record) { r.Hash = "bad" }, func(r *queue.Record) { r.Key = "bad" }, func(r *queue.Record) { r.Delivery.Data = nil }, func(r *queue.Record) { r.Delivery.From = "" }, func(r *queue.Record) { r.Delivery.Recipients = nil }, func(r *queue.Record) { r.Delivery.Recipients = make([]string, 101) }, func(r *queue.Record) { r.Delivery.MessageID = strings.Repeat("x", 321) }, func(r *queue.Record) { r.Delivery.Recipients = []string{strings.Repeat("x", 3000001)} }} {
		v := r
		change(&v)
		_, e := s.Enqueue(t.Context(), v)
		want(t, e, queue.ErrInvalid)
	}
	for _, tc := range []struct {
		lease    time.Duration
		attempts int
	}{{1, 5}, {25 * time.Hour, 5}, {time.Minute, 0}, {time.Minute, 101}} {
		_, e := s.Claim(t.Context(), tc.lease, tc.attempts)
		want(t, e, queue.ErrInvalid)
	}
	c := queue.Claim{Status: queue.Status{ID: row().ID.String()}, Token: processing().LeaseToken}
	for _, out := range []queue.Outcome{{State: queue.Pending}, {State: queue.Accepted, Delay: -1}, {State: queue.Accepted, Delay: 31 * 24 * time.Hour}, {State: queue.RetryScheduled}, {State: queue.Accepted, Failure: "private"}} {
		want(t, s.Finish(t.Context(), c, out), queue.ErrInvalid)
	}
	bad := c
	bad.Status.ID = "bad"
	want(t, s.Finish(t.Context(), bad, queue.Outcome{State: queue.Accepted}), queue.ErrInvalid)
	bad = c
	bad.Token = "bad"
	want(t, s.Finish(t.Context(), bad, queue.Outcome{State: queue.Accepted}), queue.ErrInvalid)
	var absent *Store
	_, e := absent.Enqueue(t.Context(), r)
	want(t, e, queue.ErrInvalid)
	_, e = absent.Status(t.Context(), row().ID.String())
	want(t, e, queue.ErrInvalid)
	want(t, absent.Cancel(t.Context(), row().ID.String()), queue.ErrInvalid)
	_, e = s.Status(nil, row().ID.String())
	want(t, e, queue.ErrInvalid)
	for _, target := range []error{queue.ErrInvalid, queue.ErrConflict, queue.ErrNotFound, context.Canceled, context.DeadlineExceeded} {
		want(t, safe(errors.Join(errors.New("private"), target)), target)
	}
	want(t, safe(query.ErrNotFound), queue.ErrNotFound)
	want(t, safe(&native.NotFoundError{}), queue.ErrNotFound)
	want(t, safe(errors.New("private")), queue.ErrUnavailable)
	must(t, safe(nil))
}
func TestTransactionAndClockFailures(t *testing.T) {
	for _, mode := range []string{"begin", "clock", "empty clock", "scan clock", "claim lock", "facade read", "update", "commit"} {
		t.Run(mode, func(t *testing.T) {
			s, m := fixture(t)
			j := row()
			failure := errors.New("private operational detail")
			if mode == "begin" {
				m.ExpectBegin().WillReturnError(failure)
			} else {
				m.ExpectBegin()
				switch mode {
				case "clock":
					m.ExpectQuery(`SELECT clock_timestamp`).WillReturnError(failure)
				case "empty clock":
					m.ExpectQuery(`SELECT clock_timestamp`).WillReturnRows(sqlmock.NewRows([]string{"time"}))
				case "scan clock":
					m.ExpectQuery(`SELECT clock_timestamp`).WillReturnRows(sqlmock.NewRows([]string{"time"}).AddRow("not time"))
				default:
					clockStep(m)
					if mode == "claim lock" {
						m.ExpectQuery(`SELECT.*FOR UPDATE SKIP LOCKED`).WillReturnError(failure)
					} else {
						m.ExpectQuery(`SELECT.*FOR UPDATE SKIP LOCKED`).WillReturnRows(result(j, "id"))
						if mode == "facade read" {
							m.ExpectQuery(`SELECT.*gomnium_mailer_jobs`).WillReturnError(failure)
						} else {
							m.ExpectQuery(`SELECT.*gomnium_mailer_jobs`).WillReturnRows(result(j))
							if mode == "update" {
								m.ExpectExec(`UPDATE.*gomnium_mailer_jobs`).WillReturnError(failure)
							} else {
								updateStep(m, j)
							}
						}
					}
				}
				if mode == "commit" {
					m.ExpectCommit().WillReturnError(failure)
				} else {
					m.ExpectRollback()
				}
			}
			_, e := s.Claim(t.Context(), time.Minute, 5)
			want(t, e, queue.ErrUnavailable)
		})
	}
	// Lock/read errors apply to all administrative transitions and completions.
	for _, op := range []string{"cancel", "delete", "finish"} {
		for step := 0; step < 2; step++ {
			t.Run(fmt.Sprintf("%s_%d", op, step), func(t *testing.T) {
				s, m := fixture(t)
				j := processing()
				m.ExpectBegin()
				if step == 0 {
					m.ExpectQuery(`SELECT.*FOR UPDATE`).WillReturnError(errors.New("private"))
				} else {
					m.ExpectQuery(`SELECT.*FOR UPDATE`).WillReturnRows(result(j, "id"))
					m.ExpectQuery(`SELECT.*gomnium_mailer_jobs`).WillReturnError(errors.New("private"))
				}
				m.ExpectRollback()
				var e error
				switch op {
				case "cancel":
					e = s.Cancel(t.Context(), j.ID.String())
				case "delete":
					e = s.Delete(t.Context(), j.ID.String())
				case "finish":
					e = s.Finish(t.Context(), queue.Claim{Status: queue.Status{ID: j.ID.String()}, Token: j.LeaseToken}, queue.Outcome{State: queue.Accepted})
				}
				want(t, e, queue.ErrUnavailable)
			})
		}
	}
}
