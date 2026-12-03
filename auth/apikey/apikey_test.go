package apikey

import (
	"errors"
	"strings"
	"testing"

	"github.com/gomnium/gomnium/auth"
	"github.com/google/uuid"
)

func TestSecretAndConfiguration(t *testing.T) {
	one, h, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	two, other, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	actual, err := Digest(one)
	if err != nil || actual != h || h == other || one == two {
		t.Fatal("generated secrets must be independently verifiable")
	}
	for _, bad := range []string{"", one + " ", strings.ToUpper(one[:4]) + one[4:], one[:len(one)-1], one + "\n"} {
		if _, err = Digest(bad); !errors.Is(err, auth.ErrCredentials) {
			t.Error("accepted malformed credential")
		}
	}
	good := Create{Name: "Inventory import", RoleID: uuid.New(), LifetimeDays: 30, Limits: Limits{PerMinute: 60}}
	if !good.Valid() {
		t.Fatal("valid service account rejected")
	}
	for _, value := range []int{-1, 0, MaxLimit + 1} {
		v := good
		v.PerMinute = value
		if v.Valid() {
			t.Fatal("accepted invalid limit")
		}
	}
	for _, days := range []int{0, MaxLifetimeDays + 1} {
		v := good
		v.LifetimeDays = days
		if v.Valid() {
			t.Fatal("accepted invalid lifetime")
		}
	}
	for _, name := range []string{"", " ", "job\rname", strings.Repeat("x", 129)} {
		v := good
		v.Name = name
		if v.Valid() {
			t.Fatal("accepted invalid name")
		}
	}
}
