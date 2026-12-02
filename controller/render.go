package controller

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
)

// Renderer writes one response using application-owned data. Implementations
// select Content-Type and write the supplied final status before the body. They
// may stream with Writer and Request.Context; cancellation must stop their work.
// Validate/encode before committing where possible. A partial write cannot be
// replaced by an error response. Implementations and their dependencies must be
// safe to share. Context enforces HEAD/body suppression on the tracked writer;
// direct use outside Controller must implement equivalent HTTP semantics.
type Renderer interface {
	Render(http.ResponseWriter, *http.Request, int, any) error
}

// JSONRenderer buffers encoding before commitment, allowing safe encoding errors.
// For unbounded/streaming output inject a custom renderer. No envelope is added.
type JSONRenderer struct{}

func (JSONRenderer) Render(w http.ResponseWriter, r *http.Request, status int, data any) error {
	if err := r.Context().Err(); err != nil {
		return err
	}
	if !bodyAllowed(status) {
		w.WriteHeader(status)
		return nil
	}
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	if err = r.Context().Err(); err != nil {
		return err
	}
	b = append(b, '\n')
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	if r.Method == http.MethodHead {
		return nil
	}
	_, err = w.Write(b)
	return err
}

// TextRenderer accepts string data only; arbitrary objects are never formatted
// implicitly. It sets text/plain with UTF-8 and supports HEAD without a body.
type TextRenderer struct{}

func (TextRenderer) Render(w http.ResponseWriter, r *http.Request, status int, data any) error {
	if err := r.Context().Err(); err != nil {
		return err
	}
	if !bodyAllowed(status) {
		w.WriteHeader(status)
		return nil
	}
	text, ok := data.(string)
	if !ok {
		return invalid("text data")
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(text)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	if r.Method == http.MethodHead {
		return nil
	}
	_, err := io.WriteString(w, text)
	return err
}
