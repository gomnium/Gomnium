package mailer

import (
	"context"
	"io"
	"io/fs"
	"path"
	"strings"
)

// Attachment contains caller-owned bytes. ContentID selects inline disposition;
// reference it as cid:ID in HTML. No resource is opened implicitly during Send.
type Attachment struct {
	Filename    string
	ContentType string
	Data        []byte
	ContentID   string // bare ASCII ID without angle brackets
}

func (a Attachment) validate() error {
	if a.Filename == "" || len(a.Filename) > 255 || !header(a.Filename) || strings.ContainsAny(a.Filename, "/\\") || (a.ContentType != "" && !validContentType(a.ContentType)) {
		return ErrInvalid
	}
	if len(a.ContentID) > 200 {
		return ErrInvalid
	}
	for _, c := range a.ContentID {
		if c < 33 || c > 126 || strings.ContainsRune("<>\"\\", c) {
			return ErrInvalid
		}
	}
	return nil
}

// AttachmentFile snapshots one explicit relative file in an application-selected
// FS. Prefer an os.Root FS to confine disk paths. Applications authorize the path;
// never pass untrusted input directly. Owned files are always closed. max must be
// positive and at most 64 MiB. No directory scanning or unbounded read occurs.
func AttachmentFile(ctx context.Context, source fs.FS, name string, max int) (Attachment, error) {
	if ctx == nil || nilValue(source) || !fs.ValidPath(name) || max < 1 || max > 64<<20 {
		return Attachment{}, ErrInvalid
	}
	if e := ctx.Err(); e != nil {
		return Attachment{}, e
	}
	f, e := source.Open(name)
	if e != nil {
		return Attachment{}, ErrAttachment
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() {
		return Attachment{}, ErrAttachment
	}
	if info.Size() > int64(max) {
		return Attachment{}, ErrLimit
	}
	b := &boundedWriter{ctx: ctx, limit: max}
	if _, e = io.Copy(b, io.LimitReader(f, int64(max)+1)); e != nil {
		if e == ErrLimit || ctx.Err() != nil {
			return Attachment{}, e
		}
		return Attachment{}, ErrAttachment
	}
	a := Attachment{Filename: path.Base(name), Data: b.Bytes()}
	if e = a.validate(); e != nil {
		return Attachment{}, e
	}
	return a, nil
}
