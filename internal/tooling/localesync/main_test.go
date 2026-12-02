package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/gomnium/gomnium/locale"
)

func TestExplicitActionsFailBeforeIOWhenUnconfigured(t *testing.T) {
	for _, name := range []string{"LOCALE_ACTION", "LOCALE_METADATA", "LOCALE_SESSION", "LOCALE_PERMISSIONS", "LOCALE_OUTPUT", "LOCALE_DATABASE_URL"} {
		t.Setenv(name, "")
	}
	t.Setenv("LOCALE_ACTION", "unknown")
	if err := run(); !errors.Is(err, locale.ErrInvalid) {
		t.Fatal(err)
	}
	t.Setenv("LOCALE_ACTION", "publish")
	if err := run(); !errors.Is(err, locale.ErrInvalid) {
		t.Fatal(err)
	}
	t.Setenv("LOCALE_OUTPUT", t.TempDir())
	if err := run(); err == nil {
		t.Fatal("operator credentials optional")
	}
	t.Setenv("LOCALE_ACTION", "sync")
	if err := run(); err == nil {
		t.Fatal("metadata manifest optional")
	}
}
func TestStrictBoundedOperatorInput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "input.json")
	for _, input := range []string{`{"unknown":true}`, `{} {}`, `not json`} {
		if err := os.WriteFile(path, []byte(input), 0600); err != nil {
			t.Fatal(err)
		}
		var value locale.Permissions
		if err := read(path, &value, 1024); !errors.Is(err, locale.ErrInvalid) {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(path, []byte(`{"Read":"locale:read"}`), 0600); err != nil {
		t.Fatal(err)
	}
	var value locale.Permissions
	if err := read(path, &value, 1024); err != nil || value.Read != "locale:read" {
		t.Fatal(value, err)
	}
	if err := read(path, &value, 1); !errors.Is(err, locale.ErrLimit) {
		t.Fatal(err)
	}
	if err := read(path+"-missing", &value, 1024); err == nil {
		t.Fatal("missing input accepted")
	}
}
