//go:build integration

package orm

import (
	"bytes"
	"context"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	pgfixture "github.com/gomnium/gomnium/internal/testing/postgres"
	"github.com/gomnium/gomnium/mailer"
	"github.com/gomnium/gomnium/mailer/internal/testing/mimecheck"
	"github.com/gomnium/gomnium/mailer/queue"
	"github.com/gomnium/gomnium/mailer/queue/orm/migrate"
	"github.com/gomnium/gomnium/mailer/queue/orm/models"
	query "github.com/gomnium/gomnium/orm"
	"github.com/google/uuid"
)

func largeComposer(t *testing.T) *mailer.Mailer {
	t.Helper()
	m, e := mailer.New(mailer.Options{From: "sender@example.com", MessageIDDomain: "mail.example.com", MaxMessageBytes: 16 << 20, MaxAttachmentBytes: 8 << 20, Transport: mailer.TransportFunc(func(context.Context, mailer.Delivery) error { return nil })})
	must(t, e)
	return m
}
func TestPostgresMultipleAttachmentsRestartRetryNearLimit(t *testing.T) {
	db, _, _ := setup(t)
	ctx := t.Context()
	m := largeComposer(t)
	directory := t.TempDir()
	invoice := bytes.Repeat([]byte("PDF-invoice\x00"), 140<<10)
	must(t, os.WriteFile(directory+"/invoice.pdf", invoice, 0600))
	root, e := os.OpenRoot(directory)
	must(t, e)
	file, e := mailer.AttachmentFile(ctx, root.FS(), "invoice.pdf", 3<<20)
	must(t, e)
	file.ContentType = "application/pdf"
	msg := mailer.Message{To: []string{"one@example.com", "two@example.com"}, Bcc: []string{"hidden@example.com"}, Subject: "Invoice", Text: "invoice text", HTML: "<p>invoice HTML<img src=\"cid:logo\"></p>", Attachments: []mailer.Attachment{
		file, {Filename: "delivery-note.pdf", ContentType: "application/pdf", Data: bytes.Repeat([]byte("delivery"), 128<<10)},
		{Filename: "report.csv", ContentType: "text/csv", Data: bytes.Repeat([]byte("name,value\nexample,123\n"), 4096)},
		{Filename: "überblick.pdf", ContentType: "application/pdf", Data: bytes.Repeat([]byte("unicode PDF"), 2048)},
		{Filename: "logo.png", ContentType: "image/png", ContentID: "logo", Data: bytes.Repeat([]byte{0, 1, 2, 3}, 128)},
	}}
	prepared, e := m.Prepare(ctx, msg)
	must(t, e)
	bound := len(prepared.Data) + 512
	if bound <= 2<<20 || bound > 8<<20 {
		t.Fatal("fixture must exceed old queue ceiling")
	}
	store, e := New(Options{DB: db, Dialect: "postgres", MaxPayloadBytes: bound})
	must(t, e)
	outbox, e := queue.New(queue.Options{Mailer: m, Store: store, MaxPayloadBytes: bound})
	must(t, e)
	// A combined-MIME overflow must leave no queue row behind.
	smaller, e := queue.New(queue.Options{Mailer: m, Store: store, MaxPayloadBytes: len(prepared.Data) - 1})
	must(t, e)
	_, e = smaller.Enqueue(ctx, msg, "oversized")
	want(t, e, mailer.ErrLimit)
	count, e := store.client.QueryJob().Count(ctx)
	must(t, e)
	if count != 0 {
		t.Fatal("partially queued overflow")
	}
	st, e := outbox.Enqueue(ctx, msg, "multiple-files")
	must(t, e)
	original := loadJob(t, store, st.ID)
	if len(original.Payload) <= 3000000 {
		t.Fatal("fixture must exercise widened PostgreSQL CHECK")
	}
	wantMessage := msg
	wantMessage.Attachments = append([]mailer.Attachment(nil), msg.Attachments...)
	for i := range wantMessage.Attachments {
		wantMessage.Attachments[i].Data = bytes.Clone(msg.Attachments[i].Data)
	}
	must(t, root.Close())
	must(t, os.Remove(directory+"/invoice.pdf"))
	for i := range msg.Attachments {
		msg.Attachments[i].Data[0] ^= 255
	}
	msg.Attachments = nil
	// Recreate both store and queue; no original message/template/file is needed.
	restarted, e := New(Options{DB: db, Dialect: "postgres", MaxPayloadBytes: bound})
	must(t, e)
	reloaded, e := queue.New(queue.Options{Mailer: m, Store: restarted, MaxPayloadBytes: bound})
	must(t, e)
	calls := 0
	send := mailer.TransportFunc(func(_ context.Context, d mailer.Delivery) error {
		mimecheck.Check(t, d, wantMessage, st.MessageID)
		calls++
		if calls == 1 {
			return &mailer.Failure{Kind: mailer.Transient}
		}
		return nil
	})
	first := worker(t, restarted, send, 5)
	found, e := first.ProcessOnce(ctx)
	must(t, e)
	if !found {
		t.Fatal("no first attempt")
	}
	status, e := reloaded.Status(ctx, st.ID)
	must(t, e)
	if status.State != queue.RetryScheduled || status.MessageID != st.MessageID {
		t.Fatal(status)
	}
	after := loadJob(t, restarted, st.ID)
	if after.Payload != original.Payload {
		t.Fatal("retry changed durable content")
	}
	second := worker(t, restarted, send, 5)
	found, e = second.ProcessOnce(ctx)
	must(t, e)
	if !found {
		t.Fatal("retry absent")
	}
	status, e = reloaded.Status(ctx, st.ID)
	must(t, e)
	if calls != 2 || status.State != queue.Accepted || status.Attempts != 2 || status.AcceptedAt == nil || !strings.HasSuffix(status.MessageID, "@mail.example.com>") {
		t.Fatal(status)
	}
	if loadJob(t, restarted, st.ID).Payload != "" {
		t.Fatal("accepted payload retained")
	}
}
func TestPostgresPayloadLimitForwardMigrationAndProcessingBounds(t *testing.T) {
	ctx := t.Context()
	db := open(t, pgfixture.Start(t))
	runner, e := migrate.New(db)
	must(t, e)
	versions, e := runner.UpTo(ctx, 1)
	must(t, e)
	if len(versions) != 1 {
		t.Fatal(versions)
	}
	store, e := New(Options{DB: db, Dialect: "postgres"})
	must(t, e)
	m := largeComposer(t)
	outbox, e := queue.New(queue.Options{Mailer: m, Store: store})
	must(t, e)
	st, e := outbox.Enqueue(ctx, queuedMessage(), "old-pending")
	must(t, e)
	before := loadJob(t, store, st.ID)
	versions, e = runner.Up(ctx)
	must(t, e)
	if len(versions) != 1 || versions[0] != "00002" {
		t.Fatal(versions)
	}
	after := loadJob(t, store, st.ID)
	if after.Payload != before.Payload || after.MessageID != before.MessageID || after.State != before.State {
		t.Fatal("forward migration changed pending content")
	}
	w := worker(t, store, func(_ context.Context, d mailer.Delivery) error {
		if d.MessageID != st.MessageID {
			t.Error("old Message-ID changed")
		}
		return nil
	}, 5)
	_, e = w.ProcessOnce(ctx)
	must(t, e)
	// A worker configured below a stored MIME size terminalizes it without send.
	large, e := New(Options{DB: db, Dialect: "postgres", MaxPayloadBytes: 8 << 20})
	must(t, e)
	q, e := queue.New(queue.Options{Mailer: m, Store: large, MaxPayloadBytes: 8 << 20})
	must(t, e)
	msg := queuedMessage()
	msg.Attachments[0].Data = bytes.Repeat([]byte("pdf"), 1<<20)
	st, e = q.Enqueue(ctx, msg, "larger-than-worker")
	must(t, e)
	calls := 0
	w = worker(t, store, func(context.Context, mailer.Delivery) error { calls++; return nil }, 5)
	_, e = w.ProcessOnce(ctx)
	must(t, e)
	status, e := q.Status(ctx, st.ID)
	must(t, e)
	if calls != 0 || status.State != queue.Failed || status.Failure != mailer.Permanent {
		t.Fatal(status)
	}
	st, e = q.Enqueue(ctx, queuedMessage(), "corrupt")
	must(t, e)
	j := models.Job{ID: uuid.MustParse(st.ID), Payload: "{not valid JSON"}
	must(t, j.Update(ctx, large.client, "Payload"))
	_, e = w.ProcessOnce(ctx)
	must(t, e)
	status, e = q.Status(ctx, st.ID)
	must(t, e)
	if calls != 0 || status.State != queue.Failed {
		t.Fatal("corrupt payload sent")
	}
}
func TestPostgresConcurrentLargerQueuedSends(t *testing.T) {
	db, _, _ := setup(t)
	ctx := t.Context()
	store, e := New(Options{DB: db, Dialect: "postgres", MaxPayloadBytes: 8 << 20})
	must(t, e)
	m := largeComposer(t)
	q, e := queue.New(queue.Options{Mailer: m, Store: store, MaxPayloadBytes: 8 << 20})
	must(t, e)
	msg := queuedMessage()
	msg.Attachments = append(msg.Attachments, mailer.Attachment{Filename: "delivery-note.pdf", Data: bytes.Repeat([]byte("pdf"), 1<<20)})
	for i := 0; i < 4; i++ {
		_, e = q.Enqueue(ctx, msg, "")
		must(t, e)
	}
	var sent atomic.Int32
	w := worker(t, store, func(ctx context.Context, d mailer.Delivery) error { sent.Add(1); return ctx.Err() }, 5)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Go(func() {
			found, e := w.ProcessOnce(ctx)
			if e != nil || !found {
				t.Error("concurrent processing failed", found, e)
			}
		})
	}
	wg.Wait()
	if sent.Load() != 4 {
		t.Fatal(sent.Load())
	}
	count, e := store.client.QueryJob().Where(query.Eq("State", string(queue.Accepted))).Count(ctx)
	must(t, e)
	if count != 4 {
		t.Fatal("missing accepted jobs")
	}
}

func TestPostgresMaximumConfiguredQueuePayload(t *testing.T) {
	db, _, _ := setup(t)
	ctx := t.Context()
	store, e := New(Options{DB: db, Dialect: "postgres", MaxPayloadBytes: queue.MaxPayloadBytes})
	must(t, e)
	composer, e := mailer.New(mailer.Options{From: "sender@example.com", MessageIDDomain: "example.com", MaxMessageBytes: 64 << 20, MaxAttachmentBytes: 16 << 20, Transport: mailer.TransportFunc(func(context.Context, mailer.Delivery) error { return nil })})
	must(t, e)
	q, e := queue.New(queue.Options{Mailer: composer, Store: store, MaxPayloadBytes: queue.MaxPayloadBytes})
	must(t, e)
	data := bytes.Repeat([]byte("x"), 11<<20)
	msg := mailer.Message{To: []string{"user@example.com"}, Text: "large message", Attachments: []mailer.Attachment{{Filename: "invoice.pdf", ContentType: "application/pdf", Data: data}, {Filename: "delivery-note.pdf", ContentType: "application/pdf", Data: data}}}
	st, e := q.Enqueue(ctx, msg, "upper-bound")
	must(t, e)
	w := worker(t, store, func(_ context.Context, d mailer.Delivery) error {
		if len(d.Data) < 30<<20 || len(d.Data) > queue.MaxPayloadBytes {
			t.Error("maximum configuration did not exercise a near-ceiling MIME snapshot")
		}
		mimecheck.Check(t, d, msg, st.MessageID)
		return nil
	}, 5)
	found, e := w.ProcessOnce(ctx)
	must(t, e)
	if !found {
		t.Fatal("large job not found")
	}
	status, e := q.Status(ctx, st.ID)
	must(t, e)
	if status.State != queue.Accepted {
		t.Fatal(status)
	}
}
