package router

import (
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

const maxSPAIndexBytes = 1 << 20

// SPAOptions configures explicitly public frontend history fallback. FS must be
// trusted (for example embed.FS, fs.Sub of it, or an application-owned os.Root.FS).
// Only the fixed Index is read; requested URLs never select filesystem resources.
// Index defaults to index.html and must be a nonhidden regular file, 1 byte–1 MiB.
// Prefix defaults to /; other prefixes are literal group prefixes without a
// trailing slash. ExcludePrefixes adds absolute URL prefixes to the always-excluded
// /api and /assets namespaces (also beneath Prefix). Matching respects segment
// boundaries. Exclusions cannot turn matched backend responses into SPA responses.
type SPAOptions struct {
	FS              fs.FS
	Index           string
	Prefix          string
	ExcludePrefixes []string
}

type spaFallback struct {
	index    []byte
	prefix   string
	excluded []string
}

// SetSPAFallback enables history fallback only for unmatched GET/HEAD HTML
// navigation. It validates and snapshots Index now; no filesystem is consulted
// during requests. Failed configuration preserves the previous setting. Repeated
// successful calls replace the snapshot before Finalize; configuration during or
// after finalization returns ErrFinalized. SetNotFound remains the handler for
// requests that do not qualify, regardless of setter order. No route is added.
//
// The HTML shell is public, not authentication or authorization. Exclude every
// application API namespace, including custom namespaces beyond /api. Source
// ownership remains with the caller. Concurrent setters require a concurrency-safe
// FS; no router lock is held while reading application filesystem code.
func (r *Router) SetSPAFallback(o SPAOptions) error {
	r.mu.Lock()
	frozen := r.frozen()
	r.mu.Unlock()
	if frozen {
		return ErrFinalized
	}
	spa, err := newSPAFallback(o)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.frozen() {
		return ErrFinalized
	}
	r.spa = spa
	return nil
}

func newSPAFallback(o SPAOptions) (*spaFallback, error) {
	if isNil(o.FS) {
		return nil, fmt.Errorf("%w: SPA filesystem is nil", ErrInvalidRoute)
	}
	if o.Index == "" {
		o.Index = "index.html"
	}
	if !safeFile(o.Index) {
		return nil, fmt.Errorf("%w: unsafe SPA index name", ErrInvalidRoute)
	}
	if err := validatePath(o.Prefix, true); err != nil {
		return nil, err
	}
	prefix := join("", o.Prefix)
	excluded := []string{"/api", "/assets"}
	if prefix != "" {
		excluded = append(excluded, prefix+"/api", prefix+"/assets")
	}
	for _, p := range o.ExcludePrefixes {
		if p == "" || p == "/" || validatePath(p, true) != nil {
			return nil, fmt.Errorf("%w: invalid SPA exclusion prefix", ErrInvalidRoute)
		}
	}
	excluded = append(excluded, slices.Clone(o.ExcludePrefixes)...)
	file, err := openAsset(o.FS, o.Index)
	if err != nil {
		return nil, fmt.Errorf("%w: SPA index unavailable", ErrInvalidRoute)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: SPA index must be a regular file", ErrInvalidRoute)
	}
	data, err := io.ReadAll(io.LimitReader(file, maxSPAIndexBytes+1))
	if err != nil || len(data) == 0 || len(data) > maxSPAIndexBytes {
		return nil, fmt.Errorf("%w: SPA index must be readable and 1 byte–1 MiB", ErrInvalidRoute)
	}
	return &spaFallback{index: data, prefix: prefix, excluded: excluded}, nil
}

func (s *spaFallback) handler(notFound http.Handler) http.Handler {
	if notFound == nil {
		notFound = http.NotFoundHandler()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.navigation(r) {
			notFound.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Length", strconv.Itoa(len(s.index)))
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			_, _ = w.Write(s.index)
		}
	})
}

func (s *spaFallback) navigation(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	p := r.URL.Path
	// Deliberately exclude dotted, double-encoded and ambiguous paths. SPA
	// navigation never maps a URL to an arbitrary file. Native redirects run first.
	if !strings.HasPrefix(p, "/") || strings.ContainsAny(p, ".\\%") || strings.Contains(p, "//") {
		return false
	}
	for _, c := range p {
		if unicode.IsControl(c) {
			return false
		}
	}
	escaped := strings.ToLower(r.URL.EscapedPath())
	if strings.Contains(escaped, "%2f") || strings.Contains(escaped, "%5c") {
		return false
	}
	if !withinPrefix(p, s.prefix) {
		return false
	}
	for _, prefix := range s.excluded {
		if withinPrefix(p, prefix) {
			return false
		}
	}
	if mode := r.Header.Get("Sec-Fetch-Mode"); mode != "" && mode != "navigate" {
		return false
	}
	if dest := r.Header.Get("Sec-Fetch-Dest"); dest != "" && dest != "document" && dest != "iframe" {
		return false
	}
	if r.Header.Get("X-Requested-With") != "" {
		return false
	}
	return acceptsHTML(strings.Join(r.Header.Values("Accept"), ","))
}

func withinPrefix(path, prefix string) bool {
	return prefix == "" || path == prefix || strings.HasPrefix(path, prefix+"/")
}

// Require an explicit positive text/html quality. Wildcard Accept values alone
// do not establish HTML navigation. HTML must outrank JSON/event-stream; invalid
// or contradictory HTML qualities decline.
func acceptsHTML(accept string) bool {
	htmlQuality, apiQuality := 0.0, 0.0
	for _, part := range strings.Split(accept, ",") {
		media, params, err := mime.ParseMediaType(strings.TrimSpace(part))
		if err != nil {
			return false
		}
		q := 1.0
		if value, ok := params["q"]; ok {
			q, err = strconv.ParseFloat(value, 64)
			if err != nil || !(q >= 0 && q <= 1) {
				return false
			}
		}
		if media == "text/html" {
			if q == 0 {
				return false
			}
			htmlQuality = max(htmlQuality, q)
		}
		if media == "application/json" || strings.HasSuffix(media, "+json") || media == "text/event-stream" {
			apiQuality = max(apiQuality, q)
		}
	}
	return htmlQuality > apiQuality
}
