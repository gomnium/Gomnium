package registration_test

import (
	"reflect"
	"testing"

	"github.com/gomnium/gomnium/auth"
	_ "github.com/gomnium/gomnium/auth/github"
	_ "github.com/gomnium/gomnium/auth/ldap"
	_ "github.com/gomnium/gomnium/auth/local"
	_ "github.com/gomnium/gomnium/auth/oidc"
)

func TestBlankImports(t *testing.T) {
	if !reflect.DeepEqual(auth.Providers(), []string{"github", "ldap", "local", "oidc"}) {
		t.Fatal(auth.Providers())
	}
	for _, name := range auth.Providers() {
		if _, e := auth.New(name, nil); e == nil {
			t.Fatal("missing typed options")
		}
	}
}
