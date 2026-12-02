package stdlib

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gomnium/gomnium/router"
)

func TestCompileErrorsAndHandlerPanics(t *testing.T) {
	p, _ := New(Options{})
	for _, definitions := range [][]router.Definition{{{Method: "GET", Pattern: "/x"}}, {{Method: "", Pattern: "/x", Handler: http.NotFoundHandler()}}, {{Method: "GET", Pattern: "/{", Handler: http.NotFoundHandler()}}} {
		h, err := p.Compile(definitions, http.NotFoundHandler())
		if !errors.Is(err, router.ErrInvalidRoute) || h != nil {
			t.Fatalf("%v %v", h, err)
		}
	}
	native, err := p.Compile(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := native.(*http.ServeMux); ok {
		t.Fatal("compiled handler exposes a mutable mux")
	}
	w := httptest.NewRecorder()
	native.ServeHTTP(w, httptest.NewRequest("GET", "/missing", nil))
	if w.Code != 404 {
		t.Fatal(w.Code)
	}
	h, err := p.Compile([]router.Definition{{Method: "GET", Pattern: "/x", Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("handler panic") })}}, http.NotFoundHandler())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if recover() != "handler panic" {
			t.Error("application panic converted")
		}
	}()
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/x", nil))
}
