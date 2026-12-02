package noprovider_test

import (
	"github.com/gomnium/gomnium/router"
	"testing"
)

func TestNoImplicitProvider(t *testing.T) {
	if len(router.Providers()) != 0 {
		t.Fatal(router.Providers())
	}
}
