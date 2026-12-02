package router

import (
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

type spaFSFunc func(string) (fs.File, error)

func (f spaFSFunc) Open(name string) (fs.File, error) { return f(name) }

type spaFailFile struct {
	fs.File
	operation string
}

func (f spaFailFile) Stat() (fs.FileInfo, error) {
	if f.operation == "stat" {
		return nil, errors.New("sensitive filesystem details")
	}
	return f.File.Stat()
}
func (f spaFailFile) Read(p []byte) (int, error) {
	if f.operation == "read" {
		return 0, io.ErrUnexpectedEOF
	}
	return f.File.Read(p)
}

func TestSPAValidationAndReplacement(t *testing.T) {
	source := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("first")}, "alternate.html": &fstest.MapFile{Data: []byte("second")}, "dir/file": &fstest.MapFile{Data: []byte("x")}, "empty": &fstest.MapFile{}, "huge": &fstest.MapFile{Data: make([]byte, maxSPAIndexBytes+1)}}
	r := testRouter(t)
	noerr(t, r.SetSPAFallback(SPAOptions{FS: source}))
	var typedNil spaFSFunc
	for _, options := range []SPAOptions{
		{}, {FS: typedNil}, {FS: source, Index: "missing"}, {FS: source, Index: "empty"}, {FS: source, Index: "huge"}, {FS: source, Index: "dir"},
		{FS: source, Index: "../index.html"}, {FS: source, Index: ".env"}, {FS: source, Index: "/index.html"}, {FS: source, Index: "dir/.hidden"}, {FS: source, Index: "dir\\index.html"},
		{FS: source, Prefix: "relative"}, {FS: source, Prefix: "/app/"}, {FS: source, Prefix: "/a//b"}, {FS: source, Prefix: "/%61"}, {FS: source, Prefix: "/{wild}"},
		{FS: source, ExcludePrefixes: []string{""}}, {FS: source, ExcludePrefixes: []string{"/"}}, {FS: source, ExcludePrefixes: []string{"/api/"}}, {FS: source, ExcludePrefixes: []string{"relative"}},
	} {
		wantErr(t, r.SetSPAFallback(options), ErrInvalidRoute)
	}
	for _, op := range []string{"stat", "read"} {
		faulty := spaFSFunc(func(name string) (fs.File, error) {
			file, err := source.Open(name)
			return spaFailFile{File: file, operation: op}, err
		})
		err := r.SetSPAFallback(SPAOptions{FS: faulty})
		wantErr(t, err, ErrInvalidRoute)
		if strings.Contains(err.Error(), "sensitive filesystem") {
			t.Fatal("source error disclosed")
		}
	}
	// Failed reconfiguration leaves the first valid snapshot intact.
	h, err := r.Finalize()
	noerr(t, err)
	w := httptest.NewRecorder()
	q := httptest.NewRequest("GET", "/page", nil)
	q.Header.Set("Accept", "text/html")
	h.ServeHTTP(w, q)
	if w.Body.String() != "first" {
		t.Fatal(w.Body.String())
	}
	wantErr(t, r.SetSPAFallback(SPAOptions{FS: source}), ErrFinalized)
	another := testRouter(t)
	noerr(t, another.SetSPAFallback(SPAOptions{FS: source}))
	noerr(t, another.SetSPAFallback(SPAOptions{FS: source, Index: "alternate.html", Prefix: "/"}))
	h, err = another.Finalize()
	noerr(t, err)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, q)
	if w.Body.String() != "second" {
		t.Fatal(w.Body.String())
	}
	// An index exactly at the documented bound is supported.
	source["bounded"] = &fstest.MapFile{Data: make([]byte, maxSPAIndexBytes)}
	noerr(t, testRouter(t).SetSPAFallback(SPAOptions{FS: source, Index: "bounded"}))
}

func TestSPADiskSnapshotAndSymlinkPolicy(t *testing.T) {
	directory := t.TempDir()
	noerr(t, os.WriteFile(filepath.Join(directory, "index.html"), []byte("disk shell"), 0600))
	noerr(t, os.WriteFile(filepath.Join(directory, ".env"), []byte("private"), 0600))
	noerr(t, os.Symlink(".env", filepath.Join(directory, "alias.html")))
	root, err := os.OpenRoot(directory)
	noerr(t, err)
	defer root.Close()
	r := testRouter(t)
	wantErr(t, r.SetSPAFallback(SPAOptions{FS: root.FS(), Index: "alias.html"}), ErrInvalidRoute)
	noerr(t, r.SetSPAFallback(SPAOptions{FS: root.FS()}))
	noerr(t, root.Close())
	h, err := r.Finalize()
	noerr(t, err)
	w := httptest.NewRecorder()
	q := httptest.NewRequest("GET", "/page", nil)
	q.Header.Set("Accept", "text/html")
	h.ServeHTTP(w, q)
	if w.Body.String() != "disk shell" {
		t.Fatal(w.Body.String())
	}
}

func TestSPAFinalizeDuringSourceRead(t *testing.T) {
	r := testRouter(t)
	entered, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	source := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("shell")}}
	gated := spaFSFunc(func(name string) (fs.File, error) { close(entered); <-release; return source.Open(name) })
	go func() { done <- r.SetSPAFallback(SPAOptions{FS: gated}) }()
	<-entered
	// Source callbacks execute without the configuration mutex. Finalize may win;
	// the setter must then reject publication of its now-late snapshot.
	h, err := r.Finalize()
	noerr(t, err)
	close(release)
	wantErr(t, <-done, ErrFinalized)
	w := httptest.NewRecorder()
	q := httptest.NewRequest("GET", "/page", nil)
	q.Header.Set("Accept", "text/html")
	h.ServeHTTP(w, q)
	if w.Code != http.StatusNotFound {
		t.Fatal(w.Code)
	}
}

func TestSPARejectsAmbiguousRequestPaths(t *testing.T) {
	s := &spaFallback{}
	for _, path := range []string{"relative", "/a//b", "/a\\b", "/a\x00b", "/a%2Fb"} {
		q := httptest.NewRequest("GET", "/", nil)
		q.URL.Path = path
		q.Header.Set("Accept", "text/html")
		if s.navigation(q) {
			t.Fatal("unsafe navigation", path)
		}
	}
}
