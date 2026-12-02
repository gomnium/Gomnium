package noprovider_test

import (
	"github.com/gomnium/gomnium/scheduler"
	"testing"
)

func TestNoImplicitProvider(t *testing.T) {
	if len(scheduler.Providers()) != 0 {
		t.Fatal(scheduler.Providers())
	}
}
