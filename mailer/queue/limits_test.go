package queue

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/gomnium/gomnium/mailer"
	"github.com/gomnium/gomnium/mailer/internal/testing/mimecheck"
	"testing"
)

func TestConfiguredEncodedMIMELimits(t *testing.T) {
	m, e := mailer.New(mailer.Options{From: "sender@example.com", MaxMessageBytes: 40 << 20, MaxAttachmentBytes: 16 << 20, Transport: mailer.TransportFunc(func(context.Context, mailer.Delivery) error { return nil })})
	must(t, e)
	msg := message()
	msg.Attachments = []mailer.Attachment{{Filename: "invoice.pdf", Data: bytes.Repeat([]byte("a"), 900<<10)}, {Filename: "delivery-note.pdf", Data: bytes.Repeat([]byte("b"), 900<<10)}, {Filename: "résumé.csv", ContentType: "text/csv", Data: bytes.Repeat([]byte("1,2\n"), 1024)}}
	s := &storage{}
	q, e := New(Options{Mailer: m, Store: s})
	must(t, e)
	if q.o.MaxPayloadBytes != DefaultMaxPayloadBytes {
		t.Fatal("changed default")
	}
	_, e = q.Enqueue(t.Context(), msg, "")
	want(t, e, mailer.ErrLimit)
	if len(s.record.Delivery.Data) != 0 {
		t.Fatal("partially persisted oversized MIME")
	}
	q, e = New(Options{Mailer: m, Store: s, MaxPayloadBytes: 4 << 20})
	must(t, e)
	_, e = q.Enqueue(t.Context(), msg, "")
	must(t, e)
	encoded := len(s.record.Delivery.Data)
	raw := 0
	for _, a := range msg.Attachments {
		raw += len(a.Data)
	}
	if raw >= 2<<20 || encoded <= 2<<20 {
		t.Fatal("did not test MIME/Base64 expansion", raw, encoded)
	}
	for _, bound := range []int{encoded - 1, encoded, encoded + 1} {
		store := &storage{}
		q, e = New(Options{Mailer: m, Store: store, MaxPayloadBytes: bound})
		must(t, e)
		_, e = q.Enqueue(t.Context(), msg, "")
		if bound < encoded {
			want(t, e, mailer.ErrLimit)
			if len(store.record.Delivery.Data) != 0 {
				t.Fatal("oversize persisted")
			}
		} else {
			must(t, e)
			if len(store.record.Delivery.Data) != encoded {
				t.Fatal("inconsistent encoded size")
			}
		}
	}
	for _, bound := range []int{-1, MaxPayloadBytes + 1} {
		_, e = New(Options{Mailer: m, Store: s, MaxPayloadBytes: bound})
		want(t, e, ErrInvalid)
	}
	_, e = New(Options{Mailer: m, Store: s, MaxPayloadBytes: MaxPayloadBytes})
	must(t, e)
	// Direct composer limit remains independent and can be lower than queue.
	small, e := mailer.New(mailer.Options{From: "sender@example.com", Transport: mailer.TransportFunc(func(context.Context, mailer.Delivery) error { return nil }), MaxMessageBytes: 1 << 20, MaxAttachmentBytes: 1 << 20})
	must(t, e)
	q, e = New(Options{Mailer: small, Store: s, MaxPayloadBytes: 4 << 20})
	must(t, e)
	_, e = q.Enqueue(t.Context(), msg, "")
	want(t, e, mailer.ErrLimit)
}
func BenchmarkQueueAttachments(b *testing.B) {
	for _, size := range []int{128 << 10, 3 << 20} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			s := &storage{}
			m, e := mailer.New(mailer.Options{From: "sender@example.com", MaxMessageBytes: 32 << 20, Transport: mailer.TransportFunc(func(context.Context, mailer.Delivery) error { return nil })})
			if e != nil {
				b.Fatal(e)
			}
			q, e := New(Options{Mailer: m, Store: s, MaxPayloadBytes: 16 << 20})
			if e != nil {
				b.Fatal(e)
			}
			data := bytes.Repeat([]byte("x"), size)
			msg := mailer.Message{To: []string{"user@example.com"}, Attachments: []mailer.Attachment{{Filename: "one.pdf", Data: data}, {Filename: "two.pdf", Data: data}}}
			b.ReportAllocs()
			b.SetBytes(int64(2 * size))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, e := q.Enqueue(b.Context(), msg, "stable-key"); e != nil {
					b.Fatal(e)
				}
			}
		})
	}
}

func TestSerializedMultipleAttachmentRetrySnapshot(t *testing.T) {
	m, e := mailer.New(mailer.Options{From: "sender@example.com", MessageIDDomain: "mail.example.com", Transport: mailer.TransportFunc(func(context.Context, mailer.Delivery) error { return nil })})
	must(t, e)
	msg := mailer.Message{To: []string{"one@example.com", "two@example.com"}, Bcc: []string{"hidden@example.com"}, Text: "invoice text", HTML: "<p>invoice HTML<img src=\"cid:logo\"></p>", Attachments: []mailer.Attachment{
		{Filename: "invoice.pdf", ContentType: "application/pdf", Data: bytes.Repeat([]byte("invoice"), 1024)},
		{Filename: "delivery-note.pdf", ContentType: "application/pdf", Data: []byte("delivery note")},
		{Filename: "report.csv", ContentType: "text/csv", Data: []byte("name,value\nexample,123")},
		{Filename: "überblick.pdf", ContentType: "application/pdf", Data: []byte("unicode PDF")},
		{Filename: "logo.png", ContentType: "image/png", ContentID: "logo", Data: []byte{1, 2, 3, 4}},
	}}
	s := &storage{}
	q, e := New(Options{Mailer: m, Store: s})
	must(t, e)
	_, e = q.Enqueue(t.Context(), msg, "invoice")
	must(t, e)
	snapshot, e := json.Marshal(s.record.Delivery)
	must(t, e)
	var reloaded mailer.Delivery
	must(t, json.Unmarshal(snapshot, &reloaded))
	s.claim = &Claim{Status: Status{ID: "job", Attempts: 1}, Delivery: reloaded}
	id := reloaded.MessageID
	calls := 0
	w, e := NewWorker(WorkerOptions{Store: s, Transport: mailer.TransportFunc(func(_ context.Context, d mailer.Delivery) error {
		mimecheck.Check(t, d, msg, id)
		calls++
		if calls == 1 {
			return &mailer.Failure{Kind: mailer.Transient}
		}
		return nil
	})})
	must(t, e)
	_, e = w.ProcessOnce(t.Context())
	must(t, e)
	if s.outcome.State != RetryScheduled {
		t.Fatal(s.outcome)
	}
	s.claim.Status.Attempts = 2
	_, e = w.ProcessOnce(t.Context())
	must(t, e)
	if s.outcome.State != Accepted || calls != 2 {
		t.Fatal(s.outcome)
	}
}
