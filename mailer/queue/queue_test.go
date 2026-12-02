package queue

import (
	"bytes"
	"context"
	"errors"
	"github.com/gomnium/gomnium/mailer"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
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

// This fake verifies orchestration; actual lease/concurrency semantics are tested
// separately against PostgreSQL, never certified by this in-memory fixture.
type storage struct {
	record   Record
	claim    *Claim
	outcome  Outcome
	err      error
	finished bool
	ctx      context.Context
}

func (s *storage) Enqueue(_ context.Context, r Record) (Status, error) {
	s.record = r
	return Status{ID: "job"}, s.err
}
func (s *storage) Status(context.Context, string) (Status, error)            { return Status{ID: "job"}, s.err }
func (s *storage) Cancel(context.Context, string) error                      { return s.err }
func (s *storage) Delete(context.Context, string) error                      { return s.err }
func (s *storage) Claim(context.Context, time.Duration, int) (*Claim, error) { return s.claim, s.err }
func (s *storage) Finish(ctx context.Context, _ Claim, o Outcome) error {
	s.finished = true
	s.outcome = o
	s.ctx = ctx
	return s.err
}
func fixture(t *testing.T) (*Queue, *storage) {
	t.Helper()
	m, e := mailer.New(mailer.Options{From: "sender@example.com", Transport: mailer.TransportFunc(func(context.Context, mailer.Delivery) error { return nil })})
	must(t, e)
	s := &storage{}
	q, e := New(Options{Mailer: m, Store: s})
	must(t, e)
	return q, s
}
func message() mailer.Message {
	return mailer.Message{To: []string{"user@example.com"}, Subject: "Private subject", Text: "private body", Attachments: []mailer.Attachment{{Filename: "invoice.pdf", Data: []byte("private attachment")}}}
}
func TestEnqueueSnapshotAndAPI(t *testing.T) {
	q, s := fixture(t)
	msg := message()
	got, e := q.Enqueue(t.Context(), msg, "secret idempotency key")
	must(t, e)
	if got.ID != "job" || len(s.record.Key) != 64 || len(s.record.Hash) != 64 {
		t.Fatal(got, s.record.Key)
	}
	hash := s.record.Hash
	data := bytes.Clone(s.record.Delivery.Data)
	msg.Attachments[0].Data[0] = 'X'
	msg.To[0] = "changed@example.com"
	if !bytes.Equal(data, s.record.Delivery.Data) {
		t.Fatal("not snapshotted")
	}
	_, e = q.Enqueue(t.Context(), message(), "secret idempotency key")
	must(t, e)
	if s.record.Hash != hash {
		t.Fatal("unstable hash")
	}
	_, e = q.Enqueue(t.Context(), message(), "")
	must(t, e)
	if s.record.Key != "" {
		t.Fatal("unkeyed")
	}
	_, e = q.Status(t.Context(), "job")
	must(t, e)
	must(t, q.Cancel(t.Context(), "job"))
	must(t, q.Delete(t.Context(), "job"))
	q.o.MaxPayloadBytes = 1
	_, e = q.Enqueue(t.Context(), message(), "")
	want(t, e, mailer.ErrLimit)
	_, e = q.Enqueue(t.Context(), mailer.Message{}, "")
	want(t, e, mailer.ErrInvalid)
	for _, ctx := range []context.Context{nil, t.Context()} {
		key := ""
		if ctx != nil {
			key = strings.Repeat("x", 201)
		}
		_, e = q.Enqueue(ctx, message(), key)
		want(t, e, ErrInvalid)
	}
	var nilq *Queue
	_, e = nilq.Enqueue(t.Context(), message(), "")
	want(t, e, ErrInvalid)
	_, e = nilq.Status(t.Context(), "x")
	want(t, e, ErrInvalid)
	want(t, nilq.Cancel(t.Context(), "x"), ErrInvalid)
	want(t, nilq.Delete(t.Context(), "x"), ErrInvalid)
	for _, o := range []Options{{}, {Mailer: q.o.Mailer}, {Mailer: q.o.Mailer, Store: (*storage)(nil)}, {Mailer: q.o.Mailer, Store: s, MaxPayloadBytes: -1}, {Mailer: q.o.Mailer, Store: s, MaxPayloadBytes: (32 << 20) + 1}} {
		_, e = New(o)
		want(t, e, ErrInvalid)
	}
	if isNil(1) || isNil(make(chan int)) || !isNil((mailer.TransportFunc)(nil)) {
		t.Fatal("nil handling")
	}
}
func TestWorkerStatesAndSafeLogs(t *testing.T) {
	for _, tc := range []struct {
		name    string
		err     error
		attempt int
		state   State
		failure mailer.FailureKind
	}{{"accepted", nil, 1, Accepted, ""}, {"transient", &mailer.Failure{Kind: mailer.Transient}, 1, RetryScheduled, mailer.Transient}, {"uncertain", &mailer.Failure{Kind: mailer.Uncertain}, 1, RetryScheduled, mailer.Uncertain}, {"permanent", &mailer.Failure{Kind: mailer.Permanent}, 1, Failed, mailer.Permanent}, {"auth", &mailer.Failure{Kind: mailer.Authentication}, 1, Failed, mailer.Authentication}, {"tls", &mailer.Failure{Kind: mailer.Security}, 1, Failed, mailer.Security}, {"exhausted", &mailer.Failure{Kind: mailer.Transient}, 5, Failed, mailer.Transient}, {"nil typed error", (*mailer.Failure)(nil), 1, RetryScheduled, mailer.Uncertain},
		{"unknown", errors.New("secret token private body"), 1, RetryScheduled, mailer.Uncertain}, {"untrusted classification", &mailer.Failure{Kind: "private body"}, 1, RetryScheduled, mailer.Uncertain}} {
		t.Run(tc.name, func(t *testing.T) {
			s := &storage{claim: &Claim{Status: Status{ID: "job", Attempts: tc.attempt}, Delivery: mailer.Delivery{Data: []byte("private body")}}}
			var logs bytes.Buffer
			w, e := NewWorker(WorkerOptions{Store: s, Transport: mailer.TransportFunc(func(context.Context, mailer.Delivery) error { return tc.err }), Logger: slog.New(slog.NewJSONHandler(&logs, nil))})
			must(t, e)
			worked, e := w.ProcessOnce(t.Context())
			must(t, e)
			if !worked || !s.finished || s.outcome.State != tc.state || s.outcome.Failure != tc.failure {
				t.Fatal(s.outcome, e)
			}
			if strings.Contains(logs.String(), "private") || strings.Contains(logs.String(), "secret") {
				t.Fatal("private data logged")
			}
			if tc.state == RetryScheduled && (s.outcome.Delay < 30*time.Second || s.outcome.Delay > time.Minute) {
				t.Fatal(s.outcome.Delay)
			}
		})
	}
}
func TestWorkerShutdownStorageErrorsAndDefaults(t *testing.T) {
	q, s := fixture(t)
	_ = q
	transport := mailer.TransportFunc(func(context.Context, mailer.Delivery) error { return nil })
	w, e := NewWorker(WorkerOptions{Store: s, Transport: transport})
	must(t, e)
	worked, e := w.ProcessOnce(t.Context())
	must(t, e)
	if worked {
		t.Fatal("idle")
	}
	s.err = ErrUnavailable
	_, e = w.ProcessOnce(t.Context())
	want(t, e, ErrUnavailable)
	s.err = nil
	s.claim = &Claim{Status: Status{ID: "job", Attempts: 1}}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	worked, e = w.ProcessOnce(ctx)
	want(t, e, context.Canceled)
	if !worked || !s.finished || s.outcome.State != RetryScheduled {
		t.Fatal("shutdown outcome")
	}
	s.err = nil
	w.o.Transport = mailer.TransportFunc(func(context.Context, mailer.Delivery) error { s.err = ErrUnavailable; return nil })
	_, e = w.ProcessOnce(t.Context())
	want(t, e, ErrUnavailable)
	s.err = nil
	w.o.Transport = mailer.TransportFunc(func(ctx context.Context, _ mailer.Delivery) error { <-ctx.Done(); return ctx.Err() })
	w.o.SendTimeout = time.Millisecond
	_, e = w.ProcessOnce(t.Context())
	must(t, e)
	if s.outcome.Failure != mailer.Uncertain {
		t.Fatal(s.outcome)
	}
	for i := 1; i < 100; i++ {
		d := w.delay(i)
		if d < w.o.MinDelay/2 || d > w.o.MaxDelay {
			t.Fatal(d)
		}
	}
	w.o.MinDelay = 1
	w.o.MaxDelay = 1
	for i := 0; i < 100; i++ {
		if got := w.delay(100); got != time.Nanosecond {
			t.Fatalf("invalid minimum retry delay: %s", got)
		}
	}
	_, e = w.ProcessOnce(nil)
	want(t, e, ErrInvalid)
	var absent *Worker
	_, e = absent.ProcessOnce(t.Context())
	want(t, e, ErrInvalid)
	for _, o := range []WorkerOptions{{}, {Store: s}, {Store: s, Transport: transport, MaxAttempts: -1}, {Store: s, Transport: transport, MaxAttempts: 101}, {Store: s, Transport: transport, SendTimeout: -1}, {Store: s, Transport: transport, SendTimeout: time.Duration(1<<63 - 1)}, {Store: s, Transport: transport, Lease: time.Second}, {Store: s, Transport: transport, Lease: 25 * time.Hour}, {Store: s, Transport: transport, MinDelay: -1}, {Store: s, Transport: transport, MaxDelay: time.Second}, {Store: s, Transport: transport, MaxDelay: 31 * 24 * time.Hour}} {
		_, e = NewWorker(o)
		want(t, e, ErrInvalid)
	}
}
func TestConcurrentPreparation(t *testing.T) {
	q, _ := fixture(t)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Go(func() {
			_, e := q.o.Mailer.Prepare(t.Context(), message())
			if e != nil {
				t.Error(e)
			}
		})
	}
	wg.Wait()
}
