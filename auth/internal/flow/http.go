// Package flow contains bounded HTTP support shared by browser providers.
package flow

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gomnium/gomnium/auth"
)

// URL validates trusted absolute configuration, with literal loopback exceptions.
func URL(raw string, local bool) bool {
	u, e := url.Parse(raw)
	if e != nil || u.User != nil || u.Fragment != "" || u.RawQuery != "" || u.ForceQuery || u.Hostname() == "" || u.Opaque != "" {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	return local && u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1")
}

type bounded struct{ base http.RoundTripper }

func (b bounded) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, e := b.base.RoundTrip(r)
	if e != nil {
		return nil, auth.ErrUnavailable
	}
	if resp.ContentLength > 1<<20 {
		resp.Body.Close()
		return nil, auth.ErrUnavailable
	}
	resp.Body = &body{ReadCloser: resp.Body, left: (1 << 20) + 1}
	return resp, nil
}

type body struct {
	io.ReadCloser
	left int64
}

func (b *body) Read(p []byte) (int, error) {
	if b.left <= 0 {
		return 0, auth.ErrUnavailable
	}
	if int64(len(p)) > b.left {
		p = p[:b.left]
	}
	n, e := b.ReadCloser.Read(p)
	b.left -= int64(n)
	if b.left == 0 {
		return n - 1, auth.ErrUnavailable
	}
	return n, e
}

// Client copies supplied configuration, imposes timeout/response bounds and
// rejects HTTP redirects (credentials must never follow an untrusted Location).
func Client(c *http.Client) *http.Client {
	var out http.Client
	if c != nil {
		out = *c
	}
	if out.Timeout <= 0 || out.Timeout > 15*time.Second {
		out.Timeout = 10 * time.Second
	}
	rt := out.Transport
	if rt == nil {
		rt = http.DefaultTransport
	}
	out.Transport = bounded{rt}
	out.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &out
}
func Scope(issuer, client, redirect string) string {
	return strings.Join([]string{issuer, client, redirect}, "\x00")
}
