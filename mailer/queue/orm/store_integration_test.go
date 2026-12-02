//go:build integration

package orm

import (
	"bytes"
	"context"
	"database/sql"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gomnium/gomnium/database/postgres"
	pgfixture "github.com/gomnium/gomnium/internal/testing/postgres"
	"github.com/gomnium/gomnium/mailer"
	"github.com/gomnium/gomnium/mailer/queue"
	"github.com/gomnium/gomnium/mailer/queue/orm/migrate"
	"github.com/gomnium/gomnium/mailer/queue/orm/models"
	query "github.com/gomnium/gomnium/orm"
	"github.com/google/uuid"
)

func open(t *testing.T, url string) *sql.DB {
	t.Helper()
	db, e := postgres.New(postgres.Options{URL: url, MaxOpenConns: 16})
	must(t, e)
	t.Cleanup(func() { _ = db.Close() })
	return db
}
func setup(t *testing.T) (*sql.DB, *Store, *queue.Queue) {
	t.Helper()
	url := pgfixture.Start(t)
	db := open(t, url)
	runner, e := migrate.New(db)
	must(t, e)
	versions, e := runner.Up(t.Context())
	must(t, e)
	if len(versions) != 2 {
		t.Fatal(versions)
	}
	versions, e = runner.Up(t.Context())
	must(t, e)
	if len(versions) != 0 {
		t.Fatal("non-idempotent migration")
	}
	reference := open(t, pgfixture.SeparateDatabase(t, url))
	ref, e := migrate.New(reference)
	must(t, e)
	_, e = ref.Up(t.Context())
	must(t, e)
	must(t, runner.Check(t.Context(), reference))
	store, e := New(Options{DB: db, Dialect: "postgres"})
	must(t, e)
	composer, e := mailer.New(mailer.Options{From: "sender@example.com", Transport: mailer.TransportFunc(func(context.Context, mailer.Delivery) error { return nil })})
	must(t, e)
	q, e := queue.New(queue.Options{Mailer: composer, Store: store})
	must(t, e)
	return db, store, q
}
func queuedMessage() mailer.Message {
	return mailer.Message{To: []string{"private@example.com"}, Subject: "Invoice 123", Text: "private message", HTML: "<p>private message</p>", Attachments: []mailer.Attachment{{Filename: "invoice.pdf", ContentType: "application/pdf", Data: []byte("private PDF")}}}
}
func loadJob(t *testing.T, s *Store, value string) models.Job {
	t.Helper()
	j, e := s.client.QueryJob().Where(query.Eq("ID", uuid.MustParse(value))).First(t.Context())
	must(t, e)
	return j
}
func worker(t *testing.T, s queue.Store, fn mailer.TransportFunc, attempts int) *queue.Worker {
	t.Helper()
	w, e := queue.NewWorker(queue.WorkerOptions{Store: s, Transport: fn, MaxAttempts: attempts, MinDelay: time.Nanosecond, MaxDelay: time.Nanosecond})
	must(t, e)
	return w
}
func TestPostgresDurabilityIdempotencyAndAttachments(t *testing.T) {
	db, s, q := setup(t)
	ctx := t.Context()
	msg := queuedMessage()
	st, e := q.Enqueue(ctx, msg, "invoice:123")
	must(t, e)
	if st.State != queue.Pending {
		t.Fatal(st)
	}
	msg.Attachments[0].Data[0] = 'X'
	msg.To[0] = "other@example.com"
	duplicate, e := q.Enqueue(ctx, queuedMessage(), "invoice:123")
	must(t, e)
	if duplicate.ID != st.ID || duplicate.MessageID != st.MessageID {
		t.Fatal(duplicate)
	}
	_, e = q.Enqueue(ctx, msg, "invoice:123")
	want(t, e, queue.ErrConflict)
	// Reconstruct clients, queue and worker: no in-process message state is used.
	restarted, e := New(Options{DB: db, Dialect: "postgres"})
	must(t, e)
	original := bytes.Clone([]byte(loadJob(t, s, st.ID).Payload))
	w := worker(t, restarted, func(_ context.Context, d mailer.Delivery) error {
		if !bytes.Contains(d.Data, []byte("cHJpdmF0ZSBQREY=")) || !strings.Contains(string(d.Data), "private message") || d.MessageID != st.MessageID || d.Recipients[0] != "private@example.com" {
			t.Error("durable snapshot changed")
		}
		return nil
	}, 5)
	found, e := w.ProcessOnce(ctx)
	must(t, e)
	if !found {
		t.Fatal("not processed")
	}
	got, e := q.Status(ctx, st.ID)
	must(t, e)
	if got.State != queue.Accepted || got.AcceptedAt == nil || got.Attempts != 1 || got.NextAttemptAt != nil || got.LastAttemptAt == nil {
		t.Fatal(got)
	}
	stored := loadJob(t, s, st.ID)
	if stored.Payload != "" || stored.LeaseUntil != nil || stored.LeaseToken != "" {
		t.Fatal("terminal payload retained")
	}
	if len(original) == 0 {
		t.Fatal("no durable payload")
	}
	want(t, q.Cancel(ctx, st.ID), queue.ErrConflict)
	must(t, q.Delete(ctx, st.ID))
	_, e = q.Status(ctx, st.ID)
	want(t, e, queue.ErrNotFound)
	// Deletion explicitly releases the key.
	_, e = q.Enqueue(ctx, queuedMessage(), "invoice:123")
	must(t, e)
	// Borrowed facade Close cannot close the application pool.
	must(t, restarted.client.Close())
	must(t, db.PingContext(ctx))
}
func TestPostgresRetryLimitsCancellationAndShutdown(t *testing.T) {
	_, s, q := setup(t)
	ctx := t.Context()
	for _, tc := range []struct {
		name     string
		failure  mailer.FailureKind
		attempts int
	}{{"transient", mailer.Transient, 3}, {"uncertain", mailer.Uncertain, 2}, {"permanent", mailer.Permanent, 1}, {"authentication", mailer.Authentication, 1}, {"security", mailer.Security, 1}} {
		st, e := q.Enqueue(ctx, queuedMessage(), tc.name)
		must(t, e)
		w := worker(t, s, func(context.Context, mailer.Delivery) error { return &mailer.Failure{Kind: tc.failure} }, tc.attempts)
		for n := 1; n <= tc.attempts; n++ {
			found, e := w.ProcessOnce(ctx)
			must(t, e)
			if !found {
				t.Fatal("job not due")
			}
			got, e := q.Status(ctx, st.ID)
			must(t, e)
			expected := queue.RetryScheduled
			if n == tc.attempts {
				expected = queue.Failed
			}
			if got.State != expected || got.Attempts != n || got.Failure != tc.failure || got.AcceptedAt != nil {
				t.Fatal(got)
			}
			if expected == queue.RetryScheduled && got.NextAttemptAt == nil {
				t.Fatal("no retry time")
			}
		}
		if loadJob(t, s, st.ID).Payload != "" {
			t.Fatal("failed body retained")
		}
	}
	st, e := q.Enqueue(ctx, queuedMessage(), "cancel")
	must(t, e)
	must(t, q.Cancel(ctx, st.ID))
	must(t, q.Cancel(ctx, st.ID))
	got, e := q.Status(ctx, st.ID)
	must(t, e)
	if got.State != queue.Cancelled || loadJob(t, s, st.ID).Payload != "" {
		t.Fatal(got)
	}
	must(t, q.Delete(ctx, st.ID))
	st, e = q.Enqueue(ctx, queuedMessage(), "shutdown")
	must(t, e)
	runctx, cancel := context.WithCancel(ctx)
	w := worker(t, s, func(ctx context.Context, _ mailer.Delivery) error { cancel(); <-ctx.Done(); return ctx.Err() }, 5)
	found, e := w.ProcessOnce(runctx)
	want(t, e, context.Canceled)
	if !found {
		t.Fatal("no shutdown attempt")
	}
	got, e = q.Status(ctx, st.ID)
	must(t, e)
	if got.State != queue.RetryScheduled || got.Failure != mailer.Uncertain {
		t.Fatal(got)
	}
	must(t, q.Cancel(ctx, st.ID))
}
func TestPostgresConcurrentWorkersLeaseRecoveryAndStaleCompletion(t *testing.T) {
	db, s, q := setup(t)
	ctx := t.Context()
	st, e := q.Enqueue(ctx, queuedMessage(), "concurrent")
	must(t, e)
	started, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	w := worker(t, s, func(context.Context, mailer.Delivery) error {
		if calls.Add(1) == 1 {
			close(started)
		}
		<-release
		return nil
	}, 5)
	done := make(chan error, 1)
	go func() { _, e := w.ProcessOnce(ctx); done <- e }()
	select {
	case <-started:
	case err := <-done:
		t.Fatal("worker stopped before send", err)
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not start")
	}
	want(t, q.Cancel(ctx, st.ID), queue.ErrConflict)
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Go(func() {
			found, e := w.ProcessOnce(ctx)
			if e != nil || found {
				t.Error("leased job reclaimed", found, e)
			}
		})
	}
	wg.Wait()
	close(release)
	must(t, <-done)
	if calls.Load() != 1 {
		t.Fatal(calls.Load())
	}
	// Claim without finishing simulates a crashed process. A trusted fixture
	// advances the persisted lease rather than sleeping or changing host time.
	st, e = q.Enqueue(ctx, queuedMessage(), "crashed")
	must(t, e)
	claim, e := s.Claim(ctx, 2*time.Minute, 5)
	must(t, e)
	if claim == nil {
		t.Fatal("claim absent")
	}
	u := uuid.MustParse(st.ID)
	j := models.Job{ID: u, LeaseUntil: ptr(time.Now().Add(-time.Hour))}
	must(t, j.Update(ctx, s.client, "LeaseUntil"))
	second, e := New(Options{DB: db, Dialect: "postgres"})
	must(t, e)
	recovered, e := second.Claim(ctx, 2*time.Minute, 5)
	must(t, e)
	if recovered == nil || recovered.Status.ID != st.ID || recovered.Status.Attempts != 2 || recovered.Token == claim.Token {
		t.Fatal(recovered)
	}
	want(t, s.Finish(ctx, *claim, queue.Outcome{State: queue.Accepted}), queue.ErrConflict)
	must(t, second.Finish(ctx, *recovered, queue.Outcome{State: queue.Accepted}))
	// A crash on the final attempt becomes failed, without an extra submission.
	st, e = q.Enqueue(ctx, queuedMessage(), "exhausted")
	must(t, e)
	claim, e = s.Claim(ctx, 2*time.Minute, 1)
	must(t, e)
	if claim == nil {
		t.Fatal("claim absent")
	}
	j = models.Job{ID: uuid.MustParse(st.ID), LeaseUntil: ptr(time.Now().Add(-time.Hour))}
	must(t, j.Update(ctx, s.client, "LeaseUntil"))
	claim, e = s.Claim(ctx, 2*time.Minute, 1)
	must(t, e)
	if claim != nil {
		t.Fatal("attempt bound ignored")
	}
	got, e := q.Status(ctx, st.ID)
	must(t, e)
	if got.State != queue.Failed || got.Attempts != 1 || got.Failure != mailer.Uncertain {
		t.Fatal(got)
	}
}
func ptr(v time.Time) *time.Time { return &v }
