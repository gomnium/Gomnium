package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
)

// Validator is explicit validation after successful decoding. Return an
// HTTPError with status 422 for safe business validation failures; other errors
// remain private server errors. Applications may also validate explicitly.
type Validator func(context.Context, any) error

// DecodeJSON reads one bounded, non-null JSON value into a caller-owned nonnil
// pointer. Missing/malformed bodies return 400, size overflow 413, unsupported
// media types/charsets or content encoding 415. It accepts application/json and
// application/*+json with optional UTF-8 charset. Trailing values always fail.
// The destination may be partially modified on failure: discard it. Decode into
// explicit input DTOs, never ORM models with sensitive assignable fields.
func (c *Context) DecodeJSON(dst any) error {
	r := c.Request
	if err := r.Context().Err(); err != nil {
		return err
	}
	media, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	charset := params["charset"]
	if err != nil || media != "application/json" && !(strings.HasPrefix(media, "application/") && strings.HasSuffix(media, "+json")) || charset != "" && !strings.EqualFold(charset, "utf-8") || r.Header.Get("Content-Encoding") != "" && !strings.EqualFold(r.Header.Get("Content-Encoding"), "identity") {
		return &HTTPError{Status: 415, Code: "unsupported_media_type"}
	}
	if r.Body == nil {
		return &HTTPError{Status: 400, Code: "empty_body"}
	}
	limited := http.MaxBytesReader(c.Writer, r.Body, c.options.MaxBodyBytes)
	b, err := io.ReadAll(cancelReader{ctx: r.Context(), reader: limited})
	if err != nil {
		if r.Context().Err() != nil {
			return r.Context().Err()
		}
		var size *http.MaxBytesError
		if errors.As(err, &size) {
			return &HTTPError{Status: 413, Code: "body_too_large", Cause: err}
		}
		return &HTTPError{Status: 400, Code: "invalid_body", Cause: err}
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return &HTTPError{Status: 400, Code: "empty_body"}
	}
	if bytes.Equal(bytes.TrimSpace(b), []byte("null")) {
		return &HTTPError{Status: 400, Code: "invalid_json"}
	}
	decoder := json.NewDecoder(bytes.NewReader(b))
	if c.options.RejectUnknownFields {
		decoder.DisallowUnknownFields()
	}
	if err = decoder.Decode(dst); err != nil {
		var invalid *json.InvalidUnmarshalError
		if errors.As(err, &invalid) {
			return err
		}
		return &HTTPError{Status: 400, Code: "invalid_json", Cause: err}
	}
	if err = decoder.Decode(new(any)); err != io.EOF {
		return &HTTPError{Status: 400, Code: "invalid_json", Cause: err}
	}
	if err = r.Context().Err(); err != nil {
		return err
	}
	if c.options.Validator != nil {
		return c.options.Validator(r.Context(), dst)
	}
	return nil
}

type cancelReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r cancelReader) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.reader.Read(b)
	if canceled := r.ctx.Err(); canceled != nil {
		return n, canceled
	}
	return n, err
}
