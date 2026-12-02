package filesystem

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

type boundaryDirectory struct {
	directory
	mode   string
	opened *os.File
	cancel context.CancelFunc
	stages int
}

func (b *boundaryDirectory) OpenFile(name string, flags int, mode os.FileMode) (*os.File, error) {
	if name == lockName && b.mode == "readonly marker" {
		flags = os.O_RDONLY | os.O_CREATE
	}
	if name == lockName && b.mode == "writeonly marker" {
		flags = os.O_WRONLY | os.O_CREATE
	}
	file, err := b.directory.OpenFile(name, flags, mode)
	if name == lockName {
		b.opened = file
	}
	if strings.HasSuffix(name, ".tmp") {
		b.stages++
		if b.mode == "cancel before manifest" && b.stages == 4 {
			b.cancel()
		}
	}
	return file, err
}
func (b *boundaryDirectory) Lstat(name string) (os.FileInfo, error) {
	if name == lockName {
		switch b.mode {
		case "lock lstat":
			return nil, failure
		case "lock stat":
			b.opened.Close()
		case "lock replaced":
			return b.directory.Lstat("replacement")
		}
	} else if strings.HasSuffix(name, ".json") && b.mode == "catalog lstat" {
		return nil, failure
	}
	return b.directory.Lstat(name)
}
func (b *boundaryDirectory) Link(a, c string) error {
	err := b.directory.Link(a, c)
	if b.mode == "cancel during catalogs" {
		b.cancel()
	}
	return err
}

func TestFilesystemBoundaryFailuresAndLateCancellation(t *testing.T) {
	for _, mode := range []string{"lock lstat", "lock stat", "lock replaced", "readonly marker", "writeonly marker", "catalog lstat", "cancel before manifest", "cancel during catalogs"} {
		t.Run(mode, func(t *testing.T) {
			p, r, _ := setup(t)
			must(t, r.WriteFile("replacement", []byte("keep"), 0644))
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			p.root = &boundaryDirectory{directory: r, mode: mode, cancel: cancel}
			_, err := p.Publish(ctx, snapshot(t, 1))
			if err == nil {
				t.Fatal("failure ignored")
			}
			if strings.HasPrefix(mode, "cancel") {
				want(t, err, context.Canceled)
			}
			if _, err = r.Stat("manifest.json"); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("failure committed manifest", err)
			}
		})
	}
	t.Run("manifest directory", func(t *testing.T) {
		p, r, _ := setup(t)
		must(t, r.Mkdir("manifest.json", 0755))
		_, err := p.Publish(t.Context(), snapshot(t, 1))
		if err == nil {
			t.Fatal("unrelated directory replaced")
		}
	})
	t.Run("equal version content conflict", func(t *testing.T) {
		p, r, _ := setup(t)
		_, err := p.Publish(t.Context(), snapshot(t, 1))
		must(t, err)
		m, _, err := p.manifest()
		must(t, err)
		f := m.Catalogs["en"]
		f.SHA256 = strings.Repeat("a", 64)
		f.Name = "en." + f.SHA256 + ".json"
		m.Catalogs["en"] = f
		data, err := deterministic(m)
		must(t, err)
		must(t, r.WriteFile("manifest.json", data, 0644))
		_, err = p.Publish(t.Context(), snapshot(t, 1))
		if err == nil {
			t.Fatal("same revision with different content accepted")
		}
	})
	t.Run("missing default", func(t *testing.T) {
		p, r, _ := setup(t)
		must(t, r.WriteFile("manifest.json", []byte(`{"format":"gomnium.locale.v1","revision":"1","default_language":"fr","catalogs":{"en":{"file":"x","sha256":"x","bytes":1}}}`), 0644))
		_, err := p.Publish(t.Context(), snapshot(t, 1))
		if err == nil {
			t.Fatal("missing default accepted")
		}
	})
	if _, err := deterministic(make(chan int)); err == nil {
		t.Fatal("encoding error swallowed")
	}
}
