package filesystem

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gomnium/gomnium/locale"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func want(t *testing.T, err, target error) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Fatalf("got %v want %v", err, target)
	}
}
func snapshot(t *testing.T, version uint64) *locale.Snapshot {
	t.Helper()
	s := locale.EmptyState()
	s.Version = version
	for _, l := range []locale.Language{{Tag: "en", Name: "English", Default: true, Enabled: true}, {Tag: "de", Name: "Deutsch", Fallback: "en", Enabled: true}, {Tag: "fr", Name: "Français", Fallback: "en", Enabled: true}, {Tag: "es", Name: "Spanish", Enabled: false}} {
		s.Languages[l.Tag] = l
	}
	d := locale.Descriptor{Key: "models.employee.title", SourceLanguage: "en", Source: locale.Forms{Other: "People <&> 🐈 {{.Name}}"}, Origin: locale.Model, Owner: "employee", Public: true}
	s.Messages[d.Key] = locale.Message{Descriptor: d, Revision: d.Revision()}
	private := d
	private.Key = "models.private.title"
	private.Public = false
	s.Messages[private.Key] = locale.Message{Descriptor: private, Revision: private.Revision()}
	old := d
	old.Key = "models.obsolete.title"
	s.Messages[old.Key] = locale.Message{Descriptor: old, Revision: old.Revision(), Obsolete: true}
	s.Translations[locale.Pair{Key: d.Key, Language: "de"}] = locale.Translation{Key: d.Key, Language: "de", Content: locale.Forms{Other: "Draft {{.Name}}"}, Status: locale.Draft, Revision: d.Revision(), Published: locale.Forms{Other: "Menschen {{.Name}}"}, PublishedRevision: d.Revision()}
	s.Translations[locale.Pair{Key: d.Key, Language: "fr"}] = locale.Translation{Key: d.Key, Language: "fr", Content: d.Source, Status: locale.Published, Revision: strings.Repeat("0", 64), Published: locale.Forms{Other: "OUTDATED {{.Name}}"}, PublishedRevision: strings.Repeat("0", 64)}
	snap, err := locale.NewSnapshot(s)
	must(t, err)
	return snap
}
func setup(t *testing.T) (*Publisher, *os.Root, string) {
	t.Helper()
	dir := t.TempDir()
	r, err := os.OpenRoot(dir)
	must(t, err)
	t.Cleanup(func() { r.Close() })
	p, err := New(r)
	must(t, err)
	return p, r, dir
}
func read(t *testing.T, r *os.Root, name string) []byte {
	t.Helper()
	b, err := r.ReadFile(name)
	must(t, err)
	return b
}

func TestPublicationContractDeterministicAndImmutable(t *testing.T) {
	p, r, _ := setup(t)
	snap := snapshot(t, 7)
	must(t, r.WriteFile("unrelated.json", []byte("keep"), 0644))
	manifest, err := p.Publish(t.Context(), snap)
	must(t, err)
	if manifest.Format != Format || manifest.Revision != 7 || manifest.DefaultLanguage != "en" || len(manifest.Catalogs) != 3 {
		t.Fatal(manifest)
	}
	raw := read(t, r, "manifest.json")
	if !bytes.Contains(raw, []byte(`"revision":"7"`)) {
		t.Fatal(string(raw))
	}
	for tag, f := range manifest.Catalogs {
		data := read(t, r, f.Name)
		sum := sha256.Sum256(data)
		if f.SHA256 != hex.EncodeToString(sum[:]) || f.Bytes != len(data) || f.Name != tag+"."+f.SHA256+".json" {
			t.Fatal(f)
		}
		expected, err := snap.Export(tag)
		must(t, err)
		b, err := deterministic(expected)
		must(t, err)
		if !bytes.Equal(b, data) {
			t.Fatal("native catalog changed")
		}
		if bytes.Contains(data, []byte("private")) || bytes.Contains(data, []byte("obsolete")) || bytes.Contains(data, []byte("Draft")) || bytes.Contains(data, []byte("OUTDATED")) {
			t.Fatal("private/draft/stale disclosure", string(data))
		}
		var catalog locale.Catalog
		must(t, json.Unmarshal(data, &catalog))
		if catalog.Format != locale.CatalogFormat {
			t.Fatal("missing catalog format", catalog.Format)
		}
		if tag == "fr" && catalog.MessageLanguages["models.employee.title"] != "en" {
			t.Fatal("source fallback lost")
		}
	}
	again, err := p.Publish(t.Context(), snap)
	must(t, err)
	if !bytes.Equal(raw, read(t, r, "manifest.json")) || again.Catalogs["en"] != manifest.Catalogs["en"] {
		t.Fatal("unstable publication")
	}
	other, r2, _ := setup(t)
	_, err = other.Publish(t.Context(), snap)
	must(t, err)
	if !bytes.Equal(raw, read(t, r2, "manifest.json")) {
		t.Fatal("directory or time affects hashes")
	}
	newer, err := p.Publish(t.Context(), snapshot(t, 8))
	must(t, err)
	if newer.Revision != 8 {
		t.Fatal(newer)
	}
	for _, f := range manifest.Catalogs {
		_ = read(t, r, f.Name)
	}
	if string(read(t, r, "unrelated.json")) != "keep" {
		t.Fatal("unrelated content changed")
	}
	_, err = p.Publish(t.Context(), snap)
	want(t, err, locale.ErrStale)
}
func TestPublicationRefusesConflictsAndUnsafeNames(t *testing.T) {
	for _, name := range []string{"manifest.json", lockName} {
		t.Run(name+" symlink", func(t *testing.T) {
			p, r, _ := setup(t)
			outside := filepath.Join(t.TempDir(), "outside")
			must(t, os.WriteFile(outside, []byte("KEEP"), 0644))
			must(t, r.Symlink(outside, name))
			_, err := p.Publish(t.Context(), snapshot(t, 1))
			if err == nil {
				t.Fatal("symlink accepted")
			}
			b, err := os.ReadFile(outside)
			must(t, err)
			if string(b) != "KEEP" {
				t.Fatal("escaped root")
			}
		})
	}
	p, r, _ := setup(t)
	_, err := p.Publish(t.Context(), snapshot(t, 1))
	must(t, err)
	m, data, err := p.manifest()
	must(t, err)
	// A content-address collision is not permission to overwrite another file.
	file := m.Catalogs["en"]
	must(t, r.Remove(file.Name))
	must(t, r.WriteFile(file.Name, []byte("unrelated bytes"), 0644))
	_, err = p.Publish(t.Context(), snapshot(t, 1))
	want(t, err, locale.ErrConflict)
	if !bytes.Equal(data, read(t, r, "manifest.json")) {
		t.Fatal("manifest changed on failure")
	}
	must(t, r.Remove(file.Name))
	must(t, r.Symlink("manifest.json", file.Name))
	_, err = p.Publish(t.Context(), snapshot(t, 1))
	if err == nil {
		t.Fatal("catalog symlink accepted")
	}
	for _, raw := range []string{`{}`, `{"format":"other"}`, `{"format":"gomnium.locale.v1","revision":"1","default_language":"en","catalogs":{"en":{"file":"../escape","sha256":"` + strings.Repeat("a", 64) + `","bytes":1}}}`, string(data) + "{}", strings.Repeat("x", MaxManifestBytes+1)} {
		t.Run("invalid manifest", func(t *testing.T) {
			p, r, _ := setup(t)
			must(t, r.WriteFile("manifest.json", []byte(raw), 0644))
			_, err := p.Publish(t.Context(), snapshot(t, 2))
			if err == nil {
				t.Fatal("unrelated/corrupt manifest overwritten")
			}
			if string(read(t, r, "manifest.json")) != raw {
				t.Fatal("overwrote invalid manifest")
			}
		})
	}
	p, r, _ = setup(t)
	must(t, r.WriteFile(lockName, []byte("someone else's lock"), 0644))
	_, err = p.Publish(t.Context(), snapshot(t, 1))
	want(t, err, locale.ErrConflict)
	p, r, _ = setup(t)
	_, err = p.Publish(t.Context(), snapshot(t, 1))
	must(t, err)
	m, _, err = p.manifest()
	must(t, err)
	m.DefaultLanguage = "de"
	modified, err := deterministic(m)
	must(t, err)
	must(t, r.WriteFile("manifest.json", modified, 0644))
	_, err = p.Publish(t.Context(), snapshot(t, 1))
	want(t, err, locale.ErrConflict)
	_, err = New(nil)
	want(t, err, locale.ErrInvalid)
	_, err = (*Publisher)(nil).Publish(t.Context(), snapshot(t, 1))
	want(t, err, locale.ErrInvalid)
	_, err = p.Publish(t.Context(), nil)
	want(t, err, locale.ErrInvalid)
	_, err = p.Publish(t.Context(), &locale.Snapshot{})
	want(t, err, locale.ErrInvalid)
}

type failingDirectory struct {
	directory
	fail          string
	stages, syncs int
}

var failure = errors.New("injected write failure")

func (f *failingDirectory) OpenFile(name string, flags int, mode os.FileMode) (*os.File, error) {
	if name == "." {
		f.syncs++
		if f.fail == "directory" || f.fail == "uncertain" && f.syncs == 2 {
			return nil, failure
		}
	}
	if strings.HasSuffix(name, ".tmp") {
		f.stages++
		if f.fail == "stage" || f.fail == "manifest stage" && f.stages == 4 {
			return nil, failure
		}
		if f.fail == "write" {
			return f.directory.OpenFile(name, os.O_RDONLY|os.O_CREATE|os.O_EXCL, mode)
		}
	}
	return f.directory.OpenFile(name, flags, mode)
}
func (f *failingDirectory) Link(a, b string) error {
	if f.fail == "link" {
		return failure
	}
	return f.directory.Link(a, b)
}
func (f *failingDirectory) Rename(a, b string) error {
	if f.fail == "rename" {
		return failure
	}
	return f.directory.Rename(a, b)
}
func TestFailedWritesNeverCommitPartialManifest(t *testing.T) {
	for _, phase := range []string{"stage", "manifest stage", "write", "link", "directory", "rename", "uncertain"} {
		t.Run(phase, func(t *testing.T) {
			p, r, _ := setup(t)
			old, err := p.Publish(t.Context(), snapshot(t, 1))
			must(t, err)
			before := read(t, r, "manifest.json")
			p.root = &failingDirectory{directory: r, fail: phase}
			manifest, err := p.Publish(t.Context(), snapshot(t, 2))
			if err == nil {
				t.Fatal("failure swallowed")
			}
			if phase == "uncertain" {
				want(t, err, ErrUncertain)
				if manifest.Revision != 2 {
					t.Fatal(manifest)
				}
			} else if !bytes.Equal(before, read(t, r, "manifest.json")) {
				t.Fatal("partial publication visible")
			}
			for _, f := range old.Catalogs {
				_ = read(t, r, f.Name)
			}
			p.root = r
			latest, err := p.Publish(t.Context(), snapshot(t, 2))
			must(t, err)
			if latest.Revision != 2 {
				t.Fatal(latest)
			}
		})
	}
	p, r, _ := setup(t)
	must(t, r.Close())
	_, err := p.Publish(t.Context(), snapshot(t, 1))
	if err == nil {
		t.Fatal("closed root accepted")
	}
}
func TestConcurrentPublishersAndCancellation(t *testing.T) {
	p, r, _ := setup(t)
	snap := snapshot(t, 4)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			publisher, err := New(r)
			if err == nil {
				_, err = publisher.Publish(t.Context(), snap)
			}
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	lock, err := p.lock(t.Context())
	must(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Millisecond)
	defer cancel()
	_, err = p.Publish(ctx, snapshot(t, 5))
	want(t, err, context.DeadlineExceeded)
	must(t, lock.Close())
	ctx, cancel = context.WithCancel(t.Context())
	cancel()
	_, err = p.Publish(ctx, snapshot(t, 5))
	want(t, err, context.Canceled)
	// Observers always see a complete old or new publication, including every file.
	done := make(chan struct{})
	wg.Go(func() {
		defer close(done)
		for version := uint64(5); version <= 12; version++ {
			_, err := p.Publish(t.Context(), snapshot(t, version))
			if err != nil {
				t.Error(err)
			}
		}
	})
	for {
		data := read(t, r, "manifest.json")
		var m Manifest
		must(t, json.Unmarshal(data, &m))
		for _, f := range m.Catalogs {
			b := read(t, r, f.Name)
			sum := sha256.Sum256(b)
			if f.SHA256 != hex.EncodeToString(sum[:]) {
				t.Fatal("partial file referenced")
			}
		}
		select {
		case <-done:
			wg.Wait()
			return
		default:
		}
	}
}

type crashDirectory struct{ directory }

func (c crashDirectory) Rename(string, string) error { os.Exit(23); return nil }
func TestPublisherProcess(t *testing.T) {
	path := os.Getenv("GOMNIUM_PUBLISH_TEST_ROOT")
	if path == "" {
		return
	}
	r, err := os.OpenRoot(path)
	must(t, err)
	defer r.Close()
	p, err := New(r)
	must(t, err)
	version, err := strconv.ParseUint(os.Getenv("GOMNIUM_PUBLISH_TEST_VERSION"), 10, 64)
	must(t, err)
	if os.Getenv("GOMNIUM_PUBLISH_TEST_CRASH") == "1" {
		p.root = crashDirectory{r}
	}
	_, err = p.Publish(t.Context(), snapshot(t, version))
	if errors.Is(err, locale.ErrStale) {
		os.Exit(24)
	}
	must(t, err)
}
func child(t *testing.T, dir string, version uint64, crash bool) *exec.Cmd {
	t.Helper()
	exe, err := os.Executable()
	must(t, err)
	cmd := exec.Command(exe, "-test.run=^TestPublisherProcess$")
	cmd.Env = append(os.Environ(), "GOMNIUM_PUBLISH_TEST_ROOT="+dir, "GOMNIUM_PUBLISH_TEST_VERSION="+strconv.FormatUint(version, 10), "GOMNIUM_PUBLISH_TEST_CRASH="+strconv.FormatBool(crash))
	if crash {
		cmd.Env = append(cmd.Env, "GOMNIUM_PUBLISH_TEST_CRASH=1")
	}
	return cmd
}
func TestProcessLockAndInterruptedPublication(t *testing.T) {
	p, r, dir := setup(t)
	_, err := p.Publish(t.Context(), snapshot(t, 1))
	must(t, err)
	before := read(t, r, "manifest.json")
	cmd := child(t, dir, 2, true)
	err = cmd.Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 23 {
		t.Fatalf("expected simulated interruption: %v", err)
	}
	if !bytes.Equal(before, read(t, r, "manifest.json")) {
		t.Fatal("interrupted publication replaced manifest")
	}
	lock, err := p.lock(t.Context())
	must(t, err)
	cmd = child(t, dir, 3, false)
	must(t, cmd.Start())
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		t.Fatalf("child bypassed process lock: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	if !bytes.Equal(before, read(t, r, "manifest.json")) {
		t.Fatal("child changed publication while another process held the lock")
	}
	must(t, lock.Close())
	select {
	case err := <-done:
		must(t, err)
	case <-time.After(10 * time.Second):
		cmd.Process.Kill()
		t.Fatal("lock not released")
	}
	cmd = child(t, dir, 2, false)
	err = cmd.Run()
	if !errors.As(err, &exit) || exit.ExitCode() != 24 {
		t.Fatal("older process overwrote new publication", err)
	}
}
