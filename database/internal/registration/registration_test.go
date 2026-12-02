package registration_test

import (
	"github.com/gomnium/gomnium/database"
	_ "github.com/gomnium/gomnium/database/postgres"
	"testing"
)

func TestBlankImport(t *testing.T) {
	if n := database.Providers(); len(n) != 1 || n[0] != "postgres" {
		t.Fatal(n)
	}
}
