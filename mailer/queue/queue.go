// Package queue adds optional durable submission. No goroutines are started.
// The application supplies storage, a composer and an explicit worker transport.
package queue

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"math/rand/v2"
	"reflect"
	"time"

	"github.com/gomnium/gomnium/mailer"
)

var (
	ErrInvalid     = errors.New("mailer queue: invalid configuration or payload")
	ErrNotFound    = errors.New("mailer queue: job not found")
	ErrConflict    = errors.New("mailer queue: conflicting or stale operation")
	ErrUnavailable = errors.New("mailer queue: storage unavailable")
)

type State string

const (
	Pending        State = "pending"
	Processing     State = "processing"
	RetryScheduled State = "retry_scheduled"
	Accepted       State = "accepted"
	Failed         State = "failed"
	Cancelled      State = "cancelled"
)

// Status is intentionally payload-free. Applications authorize access to IDs.
type Status struct {
	ID                                       string
	MessageID                                string
	State                                    State
	CreatedAt                                time.Time
	LastAttemptAt, NextAttemptAt, AcceptedAt *time.Time
	Attempts                                 int
	Failure                                  mailer.FailureKind
}

// Record is the persistence boundary, not an inspection response. Payload and
// idempotency hashes are private data. Store implementations must bound inputs.
type Record struct {
	Key, Hash string
	Delivery  mailer.Delivery
}

// Claim owns a single leased attempt. Token fences stale completions; Expiry is
// informational database time. Workers must have a shorter context than Lease.
type Claim struct {
	Status   Status
	Delivery mailer.Delivery
	Token    string
	Expiry   time.Time
}
type Outcome struct {
	State   State
	Failure mailer.FailureKind
	Delay   time.Duration
}

// Store transitions must be transactional. Claim increments Attempts, reclaims
// expired leases and terminates exhausted jobs without SMTP I/O. Finish compares
// lease token and clears payload on terminal states. No transaction spans Send.
type Store interface {
	Enqueue(context.Context, Record) (Status, error)
	Status(context.Context, string) (Status, error)
	Cancel(context.Context, string) error
	Claim(context.Context, time.Duration, int) (*Claim, error)
	Finish(context.Context, Claim, Outcome) error
	Delete(context.Context, string) error // terminal only; releases idempotency key
}

// DefaultMaxPayloadBytes and MaxPayloadBytes bound encoded MIME, before the
// separate JSON/base64 persistence overhead. The direct Mailer limit also applies.
const (
	DefaultMaxPayloadBytes = 2 << 20
	MaxPayloadBytes        = 32 << 20
)

type Options struct {
	Mailer          *mailer.Mailer
	Store           Store
	MaxPayloadBytes int // encoded MIME; default 2 MiB, maximum 32 MiB
}
type Queue struct{ o Options }

func isNil(v any) bool {
	if v == nil {
		return true
	}
	r := reflect.ValueOf(v)
	switch r.Kind() {
	case reflect.Pointer, reflect.Func, reflect.Map, reflect.Slice, reflect.Interface, reflect.Chan:
		return r.IsNil()
	}
	return false
}
func New(o Options) (*Queue, error) {
	if o.Mailer == nil || isNil(o.Store) {
		return nil, ErrInvalid
	}
	if o.MaxPayloadBytes == 0 {
		o.MaxPayloadBytes = DefaultMaxPayloadBytes
	}
	if o.MaxPayloadBytes < 1 || o.MaxPayloadBytes > MaxPayloadBytes {
		return nil, ErrInvalid
	}
	return &Queue{o}, nil
}

// Enqueue snapshots the fully rendered message and attachments. A nonempty key
// (max 200 bytes) is hashed. Reusing it with the same Message and resolved sender
// returns the original status; different content conflicts. Keep keys stable
// across application retries. Payloads are bounded by Options.MaxPayloadBytes (encoded MIME).
func (q *Queue) Enqueue(ctx context.Context, msg mailer.Message, key string) (Status, error) {
	if q == nil || q.o.Mailer == nil || isNil(q.o.Store) || ctx == nil || len(key) > 200 {
		return Status{}, ErrInvalid
	}
	d, e := q.o.Mailer.Prepare(ctx, msg)
	if e != nil {
		return Status{}, e
	}
	if len(d.Data) > q.o.MaxPayloadBytes {
		return Status{}, mailer.ErrLimit
	}
	b, e := json.Marshal(struct {
		Message mailer.Message
		Sender  string
	}{msg, d.From})
	if e != nil {
		return Status{}, ErrInvalid
	}
	hash := sha256.Sum256(b)
	k := ""
	if key != "" {
		h := sha256.Sum256([]byte(key))
		k = hex.EncodeToString(h[:])
	}
	return q.o.Store.Enqueue(ctx, Record{Key: k, Hash: hex.EncodeToString(hash[:]), Delivery: d})
}
func (q *Queue) Status(ctx context.Context, id string) (Status, error) {
	if q == nil || isNil(q.o.Store) {
		return Status{}, ErrInvalid
	}
	return q.o.Store.Status(ctx, id)
}
func (q *Queue) Cancel(ctx context.Context, id string) error {
	if q == nil || isNil(q.o.Store) {
		return ErrInvalid
	}
	return q.o.Store.Cancel(ctx, id)
}
func (q *Queue) Delete(ctx context.Context, id string) error {
	if q == nil || isNil(q.o.Store) {
		return ErrInvalid
	}
	return q.o.Store.Delete(ctx, id)
}

type WorkerOptions struct {
	Store              Store
	Transport          mailer.Transport
	MaxAttempts        int           // default 5, max 100; counts claims, including crashes
	Lease              time.Duration // default 2m
	SendTimeout        time.Duration // default 30s, must leave at least 5s before lease expiry
	MinDelay, MaxDelay time.Duration // default 1m and 24h
	Logger             *slog.Logger  // optional, safe fields only
}
type Worker struct{ o WorkerOptions }

func NewWorker(o WorkerOptions) (*Worker, error) {
	if isNil(o.Store) || isNil(o.Transport) {
		return nil, ErrInvalid
	}
	if o.MaxAttempts == 0 {
		o.MaxAttempts = 5
	}
	if o.Lease == 0 {
		o.Lease = 2 * time.Minute
	}
	if o.SendTimeout == 0 {
		o.SendTimeout = 30 * time.Second
	}
	if o.MinDelay == 0 {
		o.MinDelay = time.Minute
	}
	if o.MaxDelay == 0 {
		o.MaxDelay = 24 * time.Hour
	}
	if o.MaxAttempts < 1 || o.MaxAttempts > 100 || o.SendTimeout <= 0 || o.Lease < 5*time.Second || o.SendTimeout > o.Lease-5*time.Second || o.Lease > 24*time.Hour || o.MinDelay <= 0 || o.MaxDelay < o.MinDelay || o.MaxDelay > 30*24*time.Hour {
		return nil, ErrInvalid
	}
	return &Worker{o}, nil
}

// ProcessOnce claims at most one job. It returns whether work was found. SMTP
// failures are recorded, not returned; storage/shutdown failures are returned.
// Schedule this with Scheduler or an application loop. Cancellation stops Send;
// a short detached cleanup context persists the uncertain attempt when possible.
func (w *Worker) ProcessOnce(ctx context.Context) (bool, error) {
	if w == nil || ctx == nil || isNil(w.o.Store) || isNil(w.o.Transport) {
		return false, ErrInvalid
	}
	started := time.Now()
	sendctx, cancel := context.WithTimeout(ctx, w.o.SendTimeout)
	defer cancel()
	claim, e := w.o.Store.Claim(sendctx, w.o.Lease, w.o.MaxAttempts)
	if e != nil || claim == nil {
		return false, e
	}
	var senderr error
	if e = sendctx.Err(); e != nil {
		senderr = e
	} else {
		senderr = w.o.Transport.Send(sendctx, claim.Delivery)
	}
	out := Outcome{State: Accepted}
	if senderr != nil {
		out.Failure = mailer.Uncertain
		var failure *mailer.Failure
		if errors.As(senderr, &failure) && failure != nil {
			switch failure.Kind {
			case mailer.Transient, mailer.Uncertain, mailer.Permanent, mailer.Authentication, mailer.Security:
				out.Failure = failure.Kind
			}
		}
		if out.Failure == mailer.Permanent || out.Failure == mailer.Authentication || out.Failure == mailer.Security || claim.Status.Attempts >= w.o.MaxAttempts {
			out.State = Failed
		} else {
			out.State = RetryScheduled
			out.Delay = w.delay(claim.Status.Attempts)
		}
	}
	finishctx, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer done()
	e = w.o.Store.Finish(finishctx, *claim, out)
	if w.o.Logger != nil {
		w.o.Logger.LogAttrs(ctx, slog.LevelInfo, "mailer queue attempt", slog.String("job_id", claim.Status.ID), slog.Int("attempt", claim.Status.Attempts), slog.String("state", string(out.State)), slog.String("failure", string(out.Failure)), slog.Duration("duration", time.Since(started)), slog.Bool("persisted", e == nil))
	}
	if e != nil {
		return true, e
	}
	return true, ctx.Err()
}
func (w *Worker) delay(attempt int) time.Duration {
	d := w.o.MinDelay
	for i := 1; i < attempt && d < w.o.MaxDelay; i++ {
		if d > w.o.MaxDelay/2 {
			d = w.o.MaxDelay
		} else {
			d *= 2
		}
	}
	// Equal jitter is bounded, avoids zero-delay retry storms and overflow.
	low := d / 2
	if low < time.Nanosecond {
		low = time.Nanosecond
	}
	return low + time.Duration(rand.Int64N(int64(d-low)+1))
}
