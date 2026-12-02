package mailer

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"io"
	"io/fs"
	"mime"
	"mime/multipart"
	"net/mail"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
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
func composer(t *testing.T, fn TransportFunc) *Mailer {
	t.Helper()
	if fn == nil {
		fn = func(context.Context, Delivery) error { return nil }
	}
	m, e := New(Options{From: "Sender <sender@example.com>", Transport: fn})
	must(t, e)
	return m
}
func message() Message {
	return Message{To: []string{"user@example.com"}, Subject: "Hello", Text: "Hello text"}
}

type part struct {
	header mail.Header
	data   []byte
}

func parts(t *testing.T, h mail.Header, r io.Reader) []part {
	t.Helper()
	kind, p, e := mime.ParseMediaType(h.Get("Content-Type"))
	must(t, e)
	if strings.HasPrefix(kind, "multipart/") {
		reader := multipart.NewReader(r, p["boundary"])
		var result []part
		for {
			v, e := reader.NextPart()
			if e == io.EOF {
				break
			}
			must(t, e)
			result = append(result, parts(t, mail.Header(v.Header), v)...)
		}
		return result
	}
	b, e := io.ReadAll(r)
	must(t, e)
	return []part{{h, b}}
}
func TestCompositionAndMIME(t *testing.T) {
	m := composer(t, nil)
	msg := message()
	msg.From = "Jöhn Döe <sender@example.com>"
	msg.To = []string{"Alice <alice@example.com>", "bob@example.com", "alice@example.com"}
	msg.Cc = []string{"cc@example.com"}
	msg.Bcc = []string{"hidden@example.com", "bob@example.com"}
	msg.ReplyTo = []string{"one@example.com", "two@example.com"}
	msg.Subject = "Grüße 日本語"
	msg.HTML = "<p>Hello</p>"
	msg.Attachments = []Attachment{{Filename: "Rechnung ä.pdf", ContentType: "application/pdf", Data: []byte("pdf")}, {Filename: "photo.png", ContentType: "image/png", ContentID: "logo@example.com", Data: []byte("png")}, {Filename: "other", Data: []byte("bytes")}}
	d, e := m.Prepare(t.Context(), msg)
	must(t, e)
	if d.From != "sender@example.com" || len(d.Recipients) != 4 {
		t.Fatal(d.From, d.Recipients)
	}
	r, e := mail.ReadMessage(bytes.NewReader(d.Data))
	must(t, e)
	if r.Header.Get("Bcc") != "" || strings.Contains(string(d.Data), "hidden@example.com") {
		t.Fatal("Bcc leaked")
	}
	subj, e := new(mime.WordDecoder).DecodeHeader(r.Header.Get("Subject"))
	must(t, e)
	if subj != msg.Subject {
		t.Fatal(subj)
	}
	from, e := mail.ParseAddress(r.Header.Get("From"))
	must(t, e)
	if from.Name != "Jöhn Döe" {
		t.Fatal(from)
	}
	replies, e := mail.ParseAddressList(r.Header.Get("Reply-To"))
	must(t, e)
	if len(replies) != 2 {
		t.Fatal(replies)
	}
	ps := parts(t, r.Header, r.Body)
	if len(ps) != 5 {
		t.Fatal(len(ps))
	}
	names := map[string]bool{}
	inline := false
	for _, p := range ps {
		if v := p.header.Get("Content-Disposition"); v != "" {
			kind, params, e := mime.ParseMediaType(v)
			must(t, e)
			name, e := new(mime.WordDecoder).DecodeHeader(params["filename"])
			must(t, e)
			names[name] = true
			if kind == "inline" && p.header.Get("Content-ID") == "<logo@example.com>" {
				inline = true
			}
		}
	}
	if !names["Rechnung ä.pdf"] || !names["other"] || !inline {
		t.Fatal(names, inline)
	}
	// Snapshot no longer aliases source attachment data.
	before := bytes.Clone(d.Data)
	msg.Attachments[0].Data[0] = 'X'
	if !bytes.Equal(before, d.Data) {
		t.Fatal("aliased data")
	}
	for _, msg := range []Message{{Bcc: []string{"hidden@example.com"}, Text: ""}, {To: []string{"a@example.com"}, HTML: "<b>HTML</b>"}, {To: []string{"a@example.com"}, Text: "plain"}} {
		d, e := m.Prepare(t.Context(), msg)
		must(t, e)
		r, e := mail.ReadMessage(bytes.NewReader(d.Data))
		must(t, e)
		_ = parts(t, r.Header, r.Body)
	}
}
func TestInvalidMessagesAndOptions(t *testing.T) {
	m := composer(t, nil)
	for _, change := range []func(*Message){
		func(m *Message) { m.To = nil }, func(m *Message) { m.To = []string{"bad"} }, func(m *Message) { m.To = []string{"bad\r\nBcc: x@y.com"} }, func(m *Message) { m.From = "bad" }, func(m *Message) { m.Subject = "line\nnext" }, func(m *Message) { m.Subject = string([]byte{255}) }, func(m *Message) { m.Subject = strings.Repeat("s", 4097) }, func(m *Message) { m.To = make([]string, 101) }, func(m *Message) { m.To = []string{"ü@example.com"} }, func(m *Message) { m.ReplyTo = []string{"bad"} }, func(m *Message) { m.Attachments = make([]Attachment, 33) }, func(m *Message) { m.To = []string{strings.Repeat("x", 1025)} },
	} {
		msg := message()
		change(&msg)
		_, e := m.Prepare(t.Context(), msg)
		want(t, e, ErrInvalid)
	}
	for _, a := range []Attachment{{}, {Filename: "../secret"}, {Filename: "bad\\name"}, {Filename: "bad\nname"}, {Filename: strings.Repeat("a", 256)}, {Filename: "file", ContentType: "bad"}, {Filename: "file", ContentType: "text/plain; x=y"}, {Filename: "file", ContentID: "bad\n"}, {Filename: "file", ContentID: strings.Repeat("x", 201)}, {Filename: "file", ContentID: "<bad>"}} {
		msg := message()
		msg.Attachments = []Attachment{a}
		_, e := m.Prepare(t.Context(), msg)
		want(t, e, ErrInvalid)
	}
	var nilFn TransportFunc
	for _, o := range []Options{{}, {Transport: nilFn}, {Transport: m.o.Transport, From: "bad"}, {Transport: m.o.Transport, Timeout: -1}, {Transport: m.o.Transport, MaxMessageBytes: -1}, {Transport: m.o.Transport, MaxMessageBytes: 65 << 20}, {Transport: m.o.Transport, MaxAttachmentBytes: -1}, {Transport: m.o.Transport, MaxMessageBytes: 10, MaxAttachmentBytes: 20}} {
		_, e := New(o)
		want(t, e, ErrInvalid)
	}
	if nilValue(1) || nilValue(make(chan int)) {
		t.Fatal("non nil rejected")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, e := m.Prepare(ctx, message())
	want(t, e, context.Canceled)
	_, e = m.Prepare(nil, message())
	want(t, e, ErrInvalid)
	var absent *Mailer
	_, e = absent.Prepare(t.Context(), message())
	want(t, e, ErrInvalid)
	want(t, absent.Send(t.Context(), message()), ErrInvalid)
	want(t, m.Send(nil, message()), ErrInvalid)
}
func TestLimitsSendingAndTimeout(t *testing.T) {
	m := composer(t, nil)
	m.o.MaxMessageBytes = 2048
	m.o.MaxAttachmentBytes = 100
	for _, msg := range []Message{{To: message().To, Text: strings.Repeat("x", 2049)}, {To: message().To, HTML: strings.Repeat("x", 2049)}, {To: message().To, Text: strings.Repeat("x", 1100), HTML: strings.Repeat("x", 1100)}, {To: message().To, Attachments: []Attachment{{Filename: "big", Data: make([]byte, 101)}}}, {To: message().To, Text: strings.Repeat("ü", 500)}} {
		_, e := m.Prepare(t.Context(), msg)
		want(t, e, ErrLimit)
	}
	m.o.MaxAttachmentBytes = 2048
	msg := message()
	msg.Text = strings.Repeat("x", 2000)
	msg.Attachments = []Attachment{{Filename: "f", Data: make([]byte, 100)}}
	_, e := m.Prepare(t.Context(), msg)
	want(t, e, ErrLimit)
	calls := 0
	failure := errors.New("fake submission failure")
	m = composer(t, func(ctx context.Context, d Delivery) error { calls++; return failure })
	want(t, m.Send(t.Context(), message()), failure)
	want(t, m.Send(t.Context(), Message{}), ErrInvalid)
	if calls != 1 {
		t.Fatal(calls)
	}
	m = composer(t, func(ctx context.Context, _ Delivery) error { <-ctx.Done(); return ctx.Err() })
	m.o.Timeout = time.Millisecond
	want(t, m.Send(t.Context(), message()), context.DeadlineExceeded)
	b := &boundedWriter{ctx: t.Context(), limit: 1}
	_, e = b.WriteString("ab")
	want(t, e, ErrLimit)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	b.ctx = ctx
	_, e = b.Write([]byte("x"))
	want(t, e, context.Canceled)
}

//go:embed testdata/templates/*
var embedded embed.FS

func TestTemplates(t *testing.T) {
	// Subject source deliberately has no final newline: header controls are rejected.
	defs := map[string]Template{"invoice.de": {Subject: "Invoice {{.Number}}", Text: "Hello {{.Name}}", HTML: "<p>{{.Name}}</p><a href=\"{{.URL}}\">invoice</a>"}}
	templates, e := NewTemplates(defs)
	must(t, e)
	defs["invoice.de"] = Template{}
	values := map[string]any{"Name": "<script>alert(1)</script>", "Number": 123, "URL": "javascript:alert(1)"}
	msg, e := templates.Render(t.Context(), "invoice.de", message(), values, 1024)
	must(t, e)
	if msg.Subject != "Invoice 123" || !strings.Contains(msg.HTML, "&lt;script&gt;") || !strings.Contains(msg.HTML, "#ZgotmplZ") {
		t.Fatal(msg)
	}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Go(func() {
			_, e := templates.Render(t.Context(), "invoice.de", message(), values, 1024)
			if e != nil {
				t.Error(e)
			}
		})
	}
	wg.Wait()
	calls := 0
	m := composer(t, func(context.Context, Delivery) error { calls++; return nil })
	m.o.Templates = templates
	must(t, m.SendTemplate(t.Context(), "invoice.de", message(), values))
	want(t, m.SendTemplate(t.Context(), "invoice.de", message(), map[string]any{}), ErrTemplate)
	if calls != 1 {
		t.Fatal(calls)
	}
	for _, defs := range []map[string]Template{{"": {}}, {"bad\n": {}}, {"x": {Subject: "{{"}}, {"x": {Text: "{{"}}, {"x": {HTML: "{{"}}, {"x": {HTML: strings.Repeat("x", (1<<20)+1)}}} {
		_, e := NewTemplates(defs)
		want(t, e, ErrTemplate)
	}
	huge := map[string]Template{}
	for i := 0; i < 257; i++ {
		huge[strings.Repeat("x", i+1)] = Template{}
	}
	_, e = NewTemplates(huge)
	want(t, e, ErrLimit)
	for _, tc := range []struct {
		ctx  context.Context
		name string
		max  int
	}{{t.Context(), "missing", 100}, {nil, "invoice.de", 100}, {t.Context(), "invoice.de", 0}, {t.Context(), "invoice.de", 100 << 20}, {t.Context(), "invoice.de", 1}} {
		_, e := templates.Render(tc.ctx, tc.name, message(), values, tc.max)
		want(t, e, ErrTemplate)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, e = templates.Render(ctx, "invoice.de", message(), values, 1024)
	want(t, e, context.Canceled)
	var absent *Mailer
	_, e = absent.RenderTemplate(t.Context(), "x", message(), nil)
	want(t, e, ErrInvalid)
	loaded, e := LoadTemplates(embedded, map[string]TemplateFiles{"invoice": {Subject: "testdata/templates/subject.txt", Text: "testdata/templates/text.txt", HTML: "testdata/templates/body.html"}})
	must(t, e)
	_, e = loaded.Render(t.Context(), "invoice", message(), values, 2048)
	must(t, e)
	for _, source := range []fs.FS{nil, fstest.MapFS{}} {
		_, e = LoadTemplates(source, map[string]TemplateFiles{"x": {Subject: "missing"}})
		want(t, e, ErrTemplate)
	}
	_, e = LoadTemplates(embedded, map[string]TemplateFiles{"x": {Subject: "../secret"}})
	want(t, e, ErrTemplate)
	files := map[string]TemplateFiles{}
	for i := 0; i < 257; i++ {
		files[strings.Repeat("x", i+1)] = TemplateFiles{}
	}
	_, e = LoadTemplates(embedded, files)
	want(t, e, ErrTemplate)
	// Injection produced by a subject variable is checked before the transport.
	values["Number"] = "bad\r\nBcc: evil@example.com"
	want(t, m.SendTemplate(t.Context(), "invoice.de", message(), values), ErrInvalid)
}

type fileFS struct {
	fs.File
	err error
}

func (f fileFS) Open(string) (fs.File, error) { return f.File, f.err }

type testFile struct {
	fs.File
	statErr error
	readErr error
	closed  *bool
}

func (f testFile) Stat() (fs.FileInfo, error) {
	if f.statErr != nil {
		return nil, f.statErr
	}
	return f.File.Stat()
}
func (f testFile) Read(b []byte) (int, error) {
	if f.readErr != nil {
		return 0, f.readErr
	}
	return f.File.Read(b)
}
func (f testFile) Close() error { *f.closed = true; return f.File.Close() }
func TestAttachmentFiles(t *testing.T) {
	source := fstest.MapFS{"invoice.pdf": {Data: []byte("pdf")}, "big": {Data: make([]byte, 20)}, "dir": {Mode: fs.ModeDir}, "bad\nname": {Data: []byte("x")}}
	a, e := AttachmentFile(t.Context(), source, "invoice.pdf", 10)
	must(t, e)
	if a.Filename != "invoice.pdf" || string(a.Data) != "pdf" {
		t.Fatal(a)
	}
	dir := t.TempDir()
	must(t, os.WriteFile(dir+"/file", []byte("disk"), 0600))
	root, e := os.OpenRoot(dir)
	must(t, e)
	defer root.Close()
	_, e = AttachmentFile(t.Context(), root.FS(), "file", 10)
	must(t, e)
	for _, tc := range []struct {
		name string
		max  int
		err  error
	}{{"missing", 10, ErrAttachment}, {"../secret", 10, ErrInvalid}, {"big", 10, ErrLimit}, {"dir", 10, ErrAttachment}, {"invoice.pdf", 0, ErrInvalid}, {"bad\nname", 10, ErrInvalid}} {
		_, e = AttachmentFile(t.Context(), source, tc.name, tc.max)
		want(t, e, tc.err)
	}
	_, e = AttachmentFile(nil, source, "invoice.pdf", 10)
	want(t, e, ErrInvalid)
	_, e = AttachmentFile(t.Context(), nil, "x", 10)
	want(t, e, ErrInvalid)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, e = AttachmentFile(ctx, source, "invoice.pdf", 10)
	want(t, e, context.Canceled)
	for _, mode := range []string{"stat", "read", "limit", "success"} {
		closed := false
		f, e := source.Open("invoice.pdf")
		must(t, e)
		tf := testFile{File: f, closed: &closed}
		switch mode {
		case "stat":
			tf.statErr = io.ErrUnexpectedEOF
		case "read":
			tf.readErr = io.ErrUnexpectedEOF
		case "limit":
			tf.File = &growingFile{File: f}
		}
		_, e = AttachmentFile(t.Context(), fileFS{File: tf}, "invoice.pdf", 10)
		if mode == "success" {
			must(t, e)
		} else if mode == "limit" {
			want(t, e, ErrLimit)
		} else {
			want(t, e, ErrAttachment)
		}
		if !closed {
			t.Fatal("file not closed")
		}
	}
}

type growingFile struct{ fs.File }

func (f *growingFile) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'x'
	}
	return len(p), nil
}

func TestQuotedMailboxAndFilenameRoundTrip(t *testing.T) {
	m := composer(t, nil)
	msg := message()
	msg.From = `Name <"sender name"@example.com>`
	msg.To = []string{`"odd name"@example.com`}
	msg.Attachments = []Attachment{{Filename: `invoice "special"; ä.pdf`, Data: []byte("pdf")}}
	d, e := m.Prepare(t.Context(), msg)
	must(t, e)
	if d.From != `"sender name"@example.com` || d.Recipients[0] != `"odd name"@example.com` {
		t.Fatal(d.From, d.Recipients)
	}
	r, e := mail.ReadMessage(bytes.NewReader(d.Data))
	must(t, e)
	for _, p := range parts(t, r.Header, r.Body) {
		if p.header.Get("Content-Disposition") != "" {
			_, params, e := mime.ParseMediaType(p.header.Get("Content-Disposition"))
			must(t, e)
			if params["filename"] != msg.Attachments[0].Filename {
				t.Fatal(params)
			}
		}
	}
}
func TestTemplateBodyFailuresAndZeroValues(t *testing.T) {
	for _, def := range []Template{{Text: "{{.Missing}}"}, {HTML: "{{.Missing}}"}, {HTML: `<a href="{{.Name}}`}} {
		templates, e := NewTemplates(map[string]Template{"test": def})
		must(t, e)
		_, e = templates.Render(t.Context(), "test", message(), map[string]any{"Name": "user"}, 100)
		want(t, e, ErrTemplate)
	}
	var zero Mailer
	want(t, zero.Send(t.Context(), message()), ErrInvalid)
	_, e := zero.Prepare(t.Context(), message())
	want(t, e, ErrInvalid)
	var failure *Failure
	if strings.Contains(failure.Error(), "<nil>") {
		t.Fatal("unsafe error")
	}
	if strings.Contains((&Failure{Kind: "private"}).Error(), "private") {
		t.Fatal("unsafe failure kind")
	}
	b := &boundedWriter{ctx: t.Context(), limit: 1}
	_, e = b.WriteString("ab")
	want(t, e, ErrLimit)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	b.ctx = ctx
	_, e = b.WriteString("x")
	want(t, e, context.Canceled)
}
