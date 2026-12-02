package router_test

import (
	"embed"
	"fmt"
	"io/fs"
	"net/http/httptest"

	"github.com/gomnium/gomnium/router"
	"github.com/gomnium/gomnium/router/stdlib"
)

//go:embed testdata/frontend
var frontendDistribution embed.FS

func ExampleRouter_SetSPAFallback() {
	dist, err := fs.Sub(frontendDistribution, "testdata/frontend")
	if err != nil {
		panic(err)
	}
	r, err := router.New(stdlib.Name, stdlib.Options{})
	if err != nil {
		panic(err)
	}
	// Use Prefix:"" at the site root. Client assets served here use base /app/.
	err = r.SetSPAFallback(router.SPAOptions{FS: dist, Prefix: "/app", ExcludePrefixes: []string{"/rpc"}})
	if err != nil {
		panic(err)
	}
	h, err := r.Finalize()
	if err != nil {
		panic(err)
	}
	q := httptest.NewRequest("GET", "/app/users/42?tab=profile", nil)
	q.Header.Set("Accept", "text/html")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, q)
	fmt.Println(w.Code, q.URL.String(), w.Header().Get("Content-Type"))

	// Output: 200 /app/users/42?tab=profile text/html; charset=utf-8
}
