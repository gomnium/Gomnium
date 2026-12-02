package mailer

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestSendTemplateOperationDeadline(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		render, timeout, caller time.Duration
		fail                    bool
	}{
		{"success", 10 * time.Millisecond, 100 * time.Millisecond, 0, false},
		{"render then slow transport", 60 * time.Millisecond, 100 * time.Millisecond, 0, false},
		{"shorter caller", 30 * time.Millisecond, 100 * time.Millisecond, 80 * time.Millisecond, false},
		{"bounded method exceeds deadline", 120 * time.Millisecond, 100 * time.Millisecond, 0, false},
		{"render failure", 0, 100 * time.Millisecond, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx := t.Context()
				if tc.caller != 0 {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, tc.caller)
					defer cancel()
				}
				subject := "{{call .Render}}"
				if tc.fail {
					subject = "{{.Missing}}"
				}
				templates, e := NewTemplates(map[string]Template{"test": {Subject: subject, Text: "text", HTML: "<p>{{.Name}}</p>"}})
				must(t, e)
				start := time.Now()
				calls := 0
				transport := TransportFunc(func(ctx context.Context, d Delivery) error {
					calls++
					deadline, ok := ctx.Deadline()
					bound := tc.timeout
					if tc.caller != 0 {
						bound = tc.caller
					}
					if !ok || !deadline.Equal(start.Add(bound)) {
						t.Error("deadline was restarted or extended")
					}
					if tc.name == "success" {
						return nil
					}
					<-ctx.Done()
					return ctx.Err()
				})
				m, e := New(Options{From: "sender@example.com", Transport: transport, Templates: templates, Timeout: tc.timeout})
				must(t, e)
				e = m.SendTemplate(ctx, "test", message(), map[string]any{"Name": "<John>", "Render": func() string { time.Sleep(tc.render); return "subject" }})
				switch {
				case tc.fail:
					want(t, e, ErrTemplate)
					if calls != 0 {
						t.Fatal("sent render failure")
					}
				case tc.name == "success":
					must(t, e)
					if calls != 1 {
						t.Fatal(calls)
					}
				case tc.render >= tc.timeout:
					want(t, e, context.DeadlineExceeded)
					if calls != 0 || time.Since(start) != tc.render {
						t.Fatal("unbounded method was abandoned or sent")
					}
				default:
					want(t, e, context.DeadlineExceeded)
					bound := tc.timeout
					if tc.caller != 0 {
						bound = tc.caller
					}
					if time.Since(start) != bound || calls != 1 {
						t.Fatal("wrong total deadline", time.Since(start), calls)
					}
				}
			})
		})
	}
}
func TestTemplateCancellationAndEmptyRendering(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		templates, e := NewTemplates(map[string]Template{"empty": {}, "cancel": {Subject: "{{call .Cancel}}"}})
		must(t, e)
		calls := 0
		m, e := New(Options{From: "sender@example.com", Templates: templates, Transport: TransportFunc(func(context.Context, Delivery) error { calls++; return nil })})
		must(t, e)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		want(t, m.SendTemplate(ctx, "empty", message(), nil), context.Canceled)
		ctx, cancel = context.WithCancel(t.Context())
		defer cancel()
		want(t, m.SendTemplate(ctx, "cancel", message(), map[string]any{"Cancel": func() string { cancel(); return "" }}), context.Canceled)
		if calls != 0 {
			t.Fatal("transport reached after cancellation")
		}
		want(t, m.SendTemplate(nil, "empty", message(), nil), ErrInvalid)
		var absent *Mailer
		want(t, absent.SendTemplate(t.Context(), "empty", message(), nil), ErrInvalid)
	})
}
func TestMessageIDDomainsAndConcurrentTemplatedAttachments(t *testing.T) {
	for _, domain := range []string{"example.com", "mail.example.com", "EXAMPLE.COM", "xn--bcher-kva.example", strings.Repeat("a", 63) + ".example", strings.Repeat("a", 63) + "." + strings.Repeat("b", 63) + "." + strings.Repeat("c", 63) + "." + strings.Repeat("d", 61)} {
		m, e := New(Options{From: "sender@example.com", MessageIDDomain: domain, Transport: TransportFunc(func(context.Context, Delivery) error { return nil })})
		must(t, e)
		d, e := m.Prepare(t.Context(), Message{From: "sender@untrusted.example", To: []string{"a@example.com", "b@example.com"}, Text: "text"})
		must(t, e)
		if !strings.HasSuffix(d.MessageID, "@"+strings.ToLower(domain)+">") || strings.Count(string(d.Data), "Message-ID:") != 1 || !strings.Contains(string(d.Data), d.MessageID) {
			t.Fatal("invalid shared Message-ID")
		}
		next, e := m.Prepare(t.Context(), message())
		must(t, e)
		if next.MessageID == d.MessageID {
			t.Fatal("duplicate ID")
		}
	}
	for _, domain := range []string{"localhost", ".example", "example.", "a..example", "-a.example", "a-.example", "bad_name.example", "a@example.com", "example.com\r\nBcc: bad", "example.com:25", "<example.com>", "https://example.com", "bücher.example", "127.0.0.1", "[::1]", strings.Repeat("a", 64) + ".com", strings.Repeat("a.", 127) + "com"} {
		_, e := New(Options{MessageIDDomain: domain, Transport: TransportFunc(func(context.Context, Delivery) error { return nil })})
		want(t, e, ErrInvalid)
	}
	m := composer(t, nil)
	d, e := m.Prepare(t.Context(), Message{From: "sender@different.example", To: message().To})
	must(t, e)
	if !strings.HasSuffix(d.MessageID, "@gomnium.local>") {
		t.Fatal("fallback changed")
	}
	templates, e := NewTemplates(map[string]Template{"concurrent": {Subject: "Invoice {{.Number}}", Text: "text", HTML: "<p>{{.Name}}</p>"}})
	must(t, e)
	var count atomic.Int32
	var ids sync.Map
	m, e = New(Options{From: "sender@example.com", MessageIDDomain: "example.com", Templates: templates, Transport: TransportFunc(func(ctx context.Context, d Delivery) error {
		if _, found := ids.LoadOrStore(d.MessageID, true); found {
			t.Error("reused Message-ID")
		}
		count.Add(1)
		return ctx.Err()
	})})
	must(t, e)
	data := []byte(strings.Repeat("attachment", 1<<14))
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Go(func() {
			msg := message()
			msg.Attachments = []Attachment{{Filename: "invoice.pdf", Data: data}, {Filename: "report.csv", Data: data}}
			if e := m.SendTemplate(t.Context(), "concurrent", msg, map[string]any{"Name": "<John>", "Number": 123}); e != nil {
				t.Error(e)
			}
		})
	}
	wg.Wait()
	if count.Load() != 12 {
		t.Fatal(count.Load())
	}
}
