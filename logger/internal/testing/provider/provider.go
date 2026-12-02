// Package provider is a third-party registration fixture.
package provider

import (
	"io"
	"log/slog"

	"github.com/gomnium/gomnium/logger"
)

func init() {
	logger.MustRegister("fixture", func(struct{}) (*slog.Logger, error) {
		return slog.New(slog.NewTextHandler(io.Discard, nil)), nil
	}, nil)
}
