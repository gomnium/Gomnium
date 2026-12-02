package stdlib_test

import (
	"testing"

	"github.com/gomnium/gomnium/router"
	"github.com/gomnium/gomnium/router/routertest"
	"github.com/gomnium/gomnium/router/stdlib"
)

func TestContract(t *testing.T) {
	routertest.Run(t, func(t *testing.T) *router.Router {
		t.Helper()
		r, err := router.New("stdlib", stdlib.Options{})
		if err != nil {
			t.Fatal(err)
		}
		return r
	})
}
