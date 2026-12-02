package gocron

import (
	"errors"
	"testing"
	"time"

	"github.com/gomnium/gomnium/registry"
)

func TestCanonicalLocationUsesNamedRules(t *testing.T) {
	for _, name := range []string{"UTC", "Europe/Vienna", "Asia/Kolkata", "America/New_York", "Etc/GMT+2"} {
		t.Run(name, func(t *testing.T) {
			supplied, err := time.LoadLocation(name)
			must(t, err)
			got, err := canonicalLocation(supplied)
			must(t, err)
			for _, instant := range []time.Time{time.Date(2026, 3, 29, 1, 30, 0, 0, time.UTC), time.Date(2026, 10, 25, 1, 30, 0, 0, time.UTC), time.Date(2040, 7, 1, 0, 0, 0, 0, time.UTC)} {
				_, wantOffset := instant.In(supplied).Zone()
				_, gotOffset := instant.In(got).Zone()
				if gotOffset != wantOffset {
					t.Fatal(gotOffset, wantOffset)
				}
			}
			if name != "UTC" && got == supplied {
				t.Fatal("provider retained the caller's location instead of loading canonical rules")
			}
		})
	}
	for _, name := range []string{"Europe/Vienna", "CET", "Asia/Kolkata", "Etc/GMT+2"} {
		canonical, err := time.LoadLocation(name)
		must(t, err)
		_, offset := time.Now().In(canonical).Zone()
		if _, err := canonicalLocation(time.FixedZone(name, offset)); !errors.Is(err, registry.ErrInvalidOptions) {
			t.Fatalf("accepted fixed-zone impersonation %s: %v", name, err)
		}
	}
	// Equivalent UTC has no hidden representation restrictions.
	if got, err := canonicalLocation(time.FixedZone("UTC", 0)); err != nil || got != time.UTC {
		t.Fatal(got, err)
	}
}
