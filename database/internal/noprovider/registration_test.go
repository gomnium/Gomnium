package noprovider_test

import (
	"github.com/gomnium/gomnium/database"
	"testing"
)

func TestNoImplicitProvider(t *testing.T) {
	if len(database.Providers()) != 0 {
		t.Fatal(database.Providers())
	}
}
