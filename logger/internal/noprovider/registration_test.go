package noprovider_test

import (
	"github.com/gomnium/gomnium/logger"
	"testing"
)

func TestNoImplicitProvider(t *testing.T) {
	if len(logger.Providers()) != 0 {
		t.Fatal(logger.Providers())
	}
}
