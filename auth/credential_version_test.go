package auth_test

import (
	"errors"
	"github.com/gomnium/gomnium/auth"
	"strings"
	"testing"
)

func TestCredentialVersionBounds(t *testing.T) {
	for _, version := range []string{"", "opaque-revision", strings.Repeat("x", 128), strings.Repeat("x", 129), "x\x00", "x\r", "x\n"} {
		c := auth.Claims{Key: auth.Key{Provider: "local", Issuer: "local", Subject: "user"}, CredentialVersion: version}
		invalid := len(version) > 128 || strings.ContainsAny(version, "\x00\r\n")
		if e := c.Validate(); invalid && !errors.Is(e, auth.ErrToken) || !invalid && e != nil {
			t.Fatal("credential evidence validation", e)
		}
	}
}
