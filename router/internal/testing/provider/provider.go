// Package provider is a third-party-style registration fixture.
package provider

import (
	"github.com/gomnium/gomnium/router"
	"github.com/gomnium/gomnium/router/stdlib"
)

func init() {
	router.MustRegister("external-fixture", func(int) (router.Provider, error) { return stdlib.New(stdlib.Options{}) }, nil)
}
