package flow

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestURL(t *testing.T) {
	for _, raw := range []string{"", "://bad", "https://u:p@example.test", "https://example.test#f", "https://example.test?q=x", "http://remote.test", "//example.test", "https:///"} {
		if URL(raw, false) {
			t.Fatal(raw)
		}
	}
	for _, raw := range []string{"https://example.test", "http://localhost/cb", "http://127.0.0.1/cb", "http://[::1]/cb"} {
		if !URL(raw, true) {
			t.Fatal(raw)
		}
	}
}
func TestBounds(t *testing.T) {
	mode := ""
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode {
		case "length":
			w.Header().Set("Content-Length", "2097152")
		case "stream":
			w.(http.Flusher).Flush()
			w.Write([]byte(strings.Repeat("a", (1<<20)+1)))
		case "redirect":
			http.Redirect(w, r, "https://untrusted.example", 302)
		default:
			w.Write([]byte("ok"))
		}
	}))
	defer s.Close()
	c := Client(&http.Client{Timeout: time.Hour})
	if c.Timeout > 15*time.Second {
		t.Fatal("timeout")
	}
	for _, m := range []string{"", "length", "stream", "redirect"} {
		mode = m
		resp, e := c.Get(s.URL)
		if m == "length" {
			if e == nil {
				t.Fatal("length")
			}
			continue
		}
		if e != nil {
			t.Fatal(e)
		}
		b, e := io.ReadAll(resp.Body)
		resp.Body.Close()
		switch m {
		case "stream":
			if e == nil || len(b) > 1<<20 {
				t.Fatal("stream bound", len(b), e)
			}
		case "redirect":
			if resp.StatusCode != 302 {
				t.Fatal("redirect followed")
			}
		default:
			if string(b) != "ok" {
				t.Fatal("body")
			}
		}
	}
	s.Close()
	if _, e := c.Get(s.URL); e == nil {
		t.Fatal("network")
	}
	reader := &body{ReadCloser: io.NopCloser(strings.NewReader("a")), left: 0}
	if _, e := reader.Read(make([]byte, 1)); e == nil {
		t.Fatal("exhausted")
	}
	if Scope("i", "c", "r") == "" {
		t.Fatal("scope")
	}
}
