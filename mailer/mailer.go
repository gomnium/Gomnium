// Package mailer composes bounded MIME messages and submits them through an
// application-owned transport. SMTP acceptance is not mailbox delivery.
package mailer

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"net"
	"net/mail"
	"reflect"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	gomail "github.com/wneessen/go-mail"
)

var (
	ErrInvalid    = errors.New("mailer: invalid configuration or message")
	ErrLimit      = errors.New("mailer: size limit exceeded")
	ErrTemplate   = errors.New("mailer: template unavailable or rendering failed")
	ErrAttachment = errors.New("mailer: attachment unavailable")
)

// Message accepts individual RFC 5322 addresses, including display names. Lists
// preserve order and duplicates in headers; the envelope deduplicates exact
// mailbox strings across To, Cc and Bcc (without case folding).
// Callers must not mutate slices or attachment data during preparation/sending.
type Message struct {
	From                 string
	To, Cc, Bcc, ReplyTo []string
	Subject, Text, HTML  string
	Attachments          []Attachment
}

// Delivery is a prepared MIME snapshot, including the private Bcc envelope.
// Treat its bytes and slices as read-only. Transports must not retain or mutate
// them after Send returns, and must honor cancellation. Nil means acceptance,
// never delivery. Custom transports define their own concurrency/lifecycle rules.
type Delivery struct {
	From       string
	Recipients []string
	MessageID  string
	Data       []byte
}
type Transport interface {
	Send(context.Context, Delivery) error
}

// TransportFunc adapts a function for tests and application transports.
type TransportFunc func(context.Context, Delivery) error

func (f TransportFunc) Send(ctx context.Context, d Delivery) error { return f(ctx, d) }

type Options struct {
	From               string
	MessageIDDomain    string // ASCII DNS domain; default gomnium.local, never inferred from message content
	Transport          Transport
	Templates          *Templates
	Timeout            time.Duration // default 30s; includes preparation and submission
	MaxMessageBytes    int           // encoded MIME; default 10 MiB, maximum 64 MiB
	MaxAttachmentBytes int           // per attachment; default 5 MiB
}

// Mailer is immutable and may be shared if its transport supports concurrent Send.
// It never closes the supplied transport; its creator owns shutdown.
type Mailer struct{ o Options }

func New(o Options) (*Mailer, error) {
	if nilValue(o.Transport) || o.Timeout < 0 {
		return nil, ErrInvalid
	}
	if o.From != "" {
		if _, e := address(o.From); e != nil {
			return nil, e
		}
	}
	if o.MessageIDDomain == "" {
		o.MessageIDDomain = "gomnium.local"
	}
	if !messageIDDomain(o.MessageIDDomain) {
		return nil, ErrInvalid
	}
	o.MessageIDDomain = strings.ToLower(o.MessageIDDomain)
	if o.Timeout == 0 {
		o.Timeout = 30 * time.Second
	}
	if o.MaxMessageBytes == 0 {
		o.MaxMessageBytes = 10 << 20
	}
	if o.MaxAttachmentBytes == 0 {
		o.MaxAttachmentBytes = 5 << 20
	}
	if o.MaxMessageBytes < 1 || o.MaxMessageBytes > 64<<20 || o.MaxAttachmentBytes < 1 || o.MaxAttachmentBytes > o.MaxMessageBytes {
		return nil, ErrInvalid
	}
	return &Mailer{o}, nil
}
func nilValue(v any) bool {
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
func header(s string) bool { return utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl) }
func address(s string) (*mail.Address, error) {
	if len(s) > 1024 || !header(s) {
		return nil, ErrInvalid
	}
	a, e := mail.ParseAddress(s)
	if e != nil || !strings.Contains(a.Address, "@") || !header(a.Name) || !header(a.Address) {
		return nil, ErrInvalid
	}
	// SMTPUTF8 envelope local parts are deliberately outside v1. Unicode names work.
	for _, r := range a.Address {
		if r > 127 {
			return nil, ErrInvalid
		}
	}
	return a, nil
}
func (m *Mailer) Send(ctx context.Context, msg Message) error {
	if ctx == nil || m == nil || nilValue(m.o.Transport) {
		return ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, m.o.Timeout)
	defer cancel()
	return m.send(ctx, msg)
}

// send uses an already established operation deadline without restarting it.
func (m *Mailer) send(ctx context.Context, msg Message) error {
	d, e := m.Prepare(ctx, msg)
	if e != nil {
		return e
	}
	if e := ctx.Err(); e != nil {
		return e
	}
	return m.o.Transport.Send(ctx, d)
}

// Prepare validates and encodes a detached snapshot without network I/O.
func (m *Mailer) Prepare(ctx context.Context, msg Message) (Delivery, error) {
	if m == nil || ctx == nil || m.o.MaxMessageBytes < 1 {
		return Delivery{}, ErrInvalid
	}
	if e := ctx.Err(); e != nil {
		return Delivery{}, e
	}
	if msg.From == "" {
		msg.From = m.o.From
	}
	from, e := address(msg.From)
	if e != nil {
		return Delivery{}, e
	}
	if len(msg.To)+len(msg.Cc)+len(msg.Bcc) == 0 || len(msg.To)+len(msg.Cc)+len(msg.Bcc)+len(msg.ReplyTo) > 100 || len(msg.Attachments) > 32 || len(msg.Subject) > 4096 || !header(msg.Subject) {
		return Delivery{}, ErrInvalid
	}
	if len(msg.Text) > m.o.MaxMessageBytes || len(msg.HTML) > m.o.MaxMessageBytes || len(msg.Text)+len(msg.HTML) > m.o.MaxMessageBytes {
		return Delivery{}, ErrLimit
	}
	wire := gomail.NewMsg(gomail.WithNoDefaultUserAgent())
	wire.FromMailAddress(from)
	d := Delivery{From: mailbox(from), MessageID: "<" + uuid.NewString() + "@" + m.o.MessageIDDomain + ">"}
	seen := map[string]bool{}
	for i, list := range [][]string{msg.To, msg.Cc, msg.Bcc, msg.ReplyTo} {
		parsed := make([]*mail.Address, 0, len(list))
		for _, s := range list {
			a, e := address(s)
			if e != nil {
				return Delivery{}, e
			}
			parsed = append(parsed, a)
			if i < 3 && !seen[a.Address] {
				seen[a.Address] = true
				d.Recipients = append(d.Recipients, mailbox(a))
			}
		}
		switch i {
		case 0:
			wire.ToMailAddress(parsed...)
		case 1:
			wire.CcMailAddress(parsed...)
		case 2: /* Never put Bcc in headers. */
		case 3:
			wire.ReplyToMailAddress(parsed...)
		}
	}
	wire.Subject(msg.Subject)
	wire.SetMessageIDWithValue(strings.Trim(d.MessageID, "<>"))
	wire.SetDateWithValue(time.Now().UTC())
	if msg.Text != "" || msg.HTML == "" {
		wire.SetBodyString(gomail.TypeTextPlain, msg.Text)
		if msg.HTML != "" {
			wire.AddAlternativeString(gomail.TypeTextHTML, msg.HTML)
		}
	} else {
		wire.SetBodyString(gomail.TypeTextHTML, msg.HTML)
	}
	total := len(msg.Text) + len(msg.HTML)
	for _, a := range msg.Attachments {
		if e := ctx.Err(); e != nil {
			return Delivery{}, e
		}
		if e := a.validate(); e != nil {
			return Delivery{}, e
		}
		if len(a.Data) > m.o.MaxAttachmentBytes || len(a.Data) > m.o.MaxMessageBytes-total {
			return Delivery{}, ErrLimit
		}
		total += len(a.Data)
		ct := a.ContentType
		if ct == "" {
			ct = "application/octet-stream"
		}
		disposition := "attachment"
		if a.ContentID != "" {
			disposition = "inline"
		}
		opts := []gomail.FileOption{func(file *gomail.File) {
			file.Header.Set("Content-Type", mime.FormatMediaType(ct, map[string]string{"name": a.Filename}))
			file.Header.Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": a.Filename}))
		}}
		if a.ContentID != "" {
			opts = append(opts, gomail.WithFileContentID("<"+a.ContentID+">"))
			wire.EmbedReadSeeker(a.Filename, bytes.NewReader(a.Data), opts...)
		} else {
			wire.AttachReadSeeker(a.Filename, bytes.NewReader(a.Data), opts...)
		}
	}
	w := &boundedWriter{ctx: ctx, limit: m.o.MaxMessageBytes}
	if _, e := wire.WriteTo(w); e != nil {
		return Delivery{}, e
	}
	d.Data = w.Bytes()
	return d, nil
}

// boundedWriter also bounds template output, including expansion through loops.
type boundedWriter struct {
	buffer bytes.Buffer
	ctx    context.Context
	limit  int
}

func (w *boundedWriter) Write(p []byte) (int, error) {
	if e := w.ctx.Err(); e != nil {
		return 0, e
	}
	if len(p) > w.limit-w.Len() {
		return 0, ErrLimit
	}
	return w.buffer.Write(p)
}
func (w *boundedWriter) WriteString(s string) (int, error) {
	if e := w.ctx.Err(); e != nil {
		return 0, e
	}
	if len(s) > w.limit-w.Len() {
		return 0, ErrLimit
	}
	return w.buffer.WriteString(s)
}

var _ io.Writer = (*boundedWriter)(nil)

func validContentType(s string) bool {
	t, p, e := mime.ParseMediaType(s)
	return e == nil && len(p) == 0 && strings.Contains(t, "/") && header(s)
}

func (w *boundedWriter) Len() int       { return w.buffer.Len() }
func (w *boundedWriter) Bytes() []byte  { return w.buffer.Bytes() }
func (w *boundedWriter) String() string { return w.buffer.String() }

// mail.Address stores an unquoted local part. Requote it for SMTP without
// carrying the display name or angle brackets into the envelope.
func mailbox(a *mail.Address) string {
	value := (&mail.Address{Address: a.Address}).String()
	return strings.TrimSuffix(strings.TrimPrefix(value, "<"), ">")
}

func messageIDDomain(s string) bool {
	if len(s) > 253 || !strings.Contains(s, ".") || net.ParseIP(s) != nil {
		return false
	}
	for _, label := range strings.Split(s, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}
