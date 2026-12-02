package database

import (
	"database/sql"
	"errors"
	"sync"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gomnium/gomnium/registry"
)

func TestRegistryAndDefaults(t *testing.T) {
	if _, e := Default(); !errors.Is(e, ErrNoDefault) {
		t.Fatal(e)
	}
	if e := SetDefault(nil); !errors.Is(e, ErrInvalidProvider) {
		t.Fatal(e)
	}
	if _, e := New("unknown", struct{}{}); !errors.Is(e, registry.ErrNotFound) {
		t.Fatal(e)
	}
	if e := Register("bad", (func(int) (*sql.DB, error))(nil), nil); !errors.Is(e, registry.ErrInvalidFactory) {
		t.Fatal(e)
	}
	MustRegister("unit", func(_ int) (*sql.DB, error) { d, _, e := sqlmock.New(); return d, e }, nil)
	if e := Register("UNIT", func(int) (*sql.DB, error) { return nil, nil }, nil); !errors.Is(e, registry.ErrDuplicate) {
		t.Fatal(e)
	}
	if _, e := New("unit", true); !errors.Is(e, registry.ErrInvalidOptions) {
		t.Fatal(e)
	}
	MustRegister("nil", func(int) (*sql.DB, error) { return nil, nil }, nil)
	if _, e := New("nil", 0); !errors.Is(e, ErrInvalidProvider) {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	pools := make(chan *sql.DB, 10)
	for range 10 {
		wg.Go(func() {
			d, e := New("UNIT", 0)
			if e != nil {
				t.Error(e)
				return
			}
			pools <- d
		})
	}
	wg.Wait()
	close(pools)
	seen := map[*sql.DB]bool{}
	for d := range pools {
		if seen[d] {
			t.Fatal("shared factory pool")
		}
		seen[d] = true
		defer d.Close()
	}
	d, _, _ := sqlmock.New()
	defer d.Close()
	wg = sync.WaitGroup{}
	for range 10 {
		wg.Go(func() {
			if e := SetDefault(d); e != nil {
				t.Error(e)
			}
			v, e := Default()
			if e != nil || v != d {
				t.Error("default changed", e)
			}
		})
	}
	wg.Wait()
	other, _, _ := sqlmock.New()
	defer other.Close()
	if e := SetDefault(other); !errors.Is(e, ErrDefaultSet) {
		t.Fatal(e)
	}
	_ = d.Close()
	if v, e := Default(); e != nil || v != d {
		t.Fatal("ownership changed", e)
	}
	if len(Providers()) < 2 {
		t.Fatal(Providers())
	}
	defer func() { defaults.Lock(); defaults.db = nil; defaults.Unlock() }()
}
