package registration_test

import (
	"log/slog"
	"slices"
	"testing"

	"github.com/gomnium/gomnium/logger"
	_ "github.com/gomnium/gomnium/logger/internal/testing/provider"
	_ "github.com/gomnium/gomnium/logger/slog"
)

func TestBlankImport(t *testing.T) {
	before := slog.Default()
	if !slices.Equal(logger.Providers(), []string{"fixture", "slog"}) {
		t.Fatal(logger.Providers())
	}
	log, err := logger.New("FIXTURE", struct{}{})
	if err != nil {
		t.Fatal(err)
	}
	log.Info("fixture")
	// A blank import registers a factory; it does not choose provider defaults.
	if _, err = logger.New("SLOG", nil); err == nil {
		t.Fatal("nil options accepted")
	}
	if slog.Default() != before {
		t.Fatal("global default changed")
	}
}
