package noprovider_test

import (
	"testing"

	"github.com/gomnium/gomnium/auth"
)

func TestNoImportSideEffects(t *testing.T) {
	if len(auth.Providers()) != 0 {
		t.Fatal(auth.Providers())
	}
}
