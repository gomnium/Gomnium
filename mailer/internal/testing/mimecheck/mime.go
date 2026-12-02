// Package mimecheck checks complete MIME snapshots in Mailer tests. It is private
// test support, excluded from instrumentation but executed by queue unit/integration tests.
package mimecheck

import (
	"bytes"
	"encoding/base64"
	"github.com/gomnium/gomnium/mailer"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"testing"
)

type part struct {
	header mail.Header
	data   []byte
	kind   string
}

func read(t *testing.T, h mail.Header, r io.Reader) []part {
	t.Helper()
	kind, params, e := mime.ParseMediaType(h.Get("Content-Type"))
	if e != nil {
		t.Fatal(e)
	}
	if len(kind) >= 10 && kind[:10] == "multipart/" {
		m := multipart.NewReader(r, params["boundary"])
		var out []part
		for {
			p, e := m.NextRawPart()
			if e == io.EOF {
				break
			}
			if e != nil {
				t.Fatal(e)
			}
			out = append(out, read(t, mail.Header(p.Header), p)...)
		}
		return out
	}
	switch h.Get("Content-Transfer-Encoding") {
	case "base64":
		r = base64.NewDecoder(base64.StdEncoding, r)
	case "quoted-printable":
		r = quotedprintable.NewReader(r)
	}
	b, e := io.ReadAll(r)
	if e != nil {
		t.Fatal(e)
	}
	return []part{{h, b, kind}}
}

// Check validates structure, bodies, encoded filenames/types/bytes, per-disposition
// order and inline CIDs. MIME engines place related/inline parts separately from attachments.
func Check(t *testing.T, d mailer.Delivery, want mailer.Message, id string) {
	t.Helper()
	msg, e := mail.ReadMessage(bytes.NewReader(d.Data))
	if e != nil {
		t.Fatal(e)
	}
	if d.MessageID != id || msg.Header.Get("Message-ID") != id || msg.Header.Get("Bcc") != "" {
		t.Fatal("Message-ID changed or Bcc leaked")
	}
	leaves := read(t, msg.Header, msg.Body)
	normal, inline := []mailer.Attachment{}, []mailer.Attachment{}
	for _, a := range want.Attachments {
		if a.ContentID == "" {
			normal = append(normal, a)
		} else {
			inline = append(inline, a)
		}
	}
	seenNormal, seenInline, text, html := 0, 0, false, false
	for _, p := range leaves {
		if p.header.Get("Content-Disposition") == "" {
			switch p.kind {
			case "text/plain":
				text = bytes.Equal(p.data, []byte(want.Text))
			case "text/html":
				html = bytes.Equal(p.data, []byte(want.HTML))
			}
			continue
		}
		disposition, params, e := mime.ParseMediaType(p.header.Get("Content-Disposition"))
		if e != nil {
			t.Fatal(e)
		}
		var a mailer.Attachment
		switch disposition {
		case "attachment":
			if seenNormal >= len(normal) {
				t.Fatal("extra attachment")
			}
			a = normal[seenNormal]
			seenNormal++
		case "inline":
			if seenInline >= len(inline) {
				t.Fatal("extra inline image")
			}
			a = inline[seenInline]
			seenInline++
		default:
			t.Fatal("unexpected disposition")
		}
		ct := a.ContentType
		if ct == "" {
			ct = "application/octet-stream"
		}
		cid := ""
		if a.ContentID != "" {
			cid = "<" + a.ContentID + ">"
		}
		if params["filename"] != a.Filename || p.kind != ct || !bytes.Equal(p.data, a.Data) || p.header.Get("Content-ID") != cid {
			t.Fatal("attachment metadata/order/content changed", params["filename"])
		}
	}
	if seenNormal != len(normal) || seenInline != len(inline) || want.Text != "" && !text || want.HTML != "" && !html {
		t.Fatal("missing body or attachment")
	}
}
