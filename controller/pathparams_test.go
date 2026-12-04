package controller_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gomnium/gomnium/controller"
	"github.com/gomnium/gomnium/router"
	"github.com/gomnium/gomnium/router/stdlib"
)

func TestOperationPathParameters(t *testing.T) {
	r, err := router.New(stdlib.Name, stdlib.Options{})
	if err != nil {
		t.Fatal(err)
	}
	err = r.SetGuard(router.GuardFunc(func(req *http.Request, route router.Route) (router.Identity, error) {
		if req.Header.Get("Role") != "reader" || route.Name != "record.edit" {
			return router.Identity{}, router.ErrForbidden
		}
		return router.Identity{Subject: "reader"}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	group, err := r.SecureGroup("/records")
	if err != nil {
		t.Fatal(err)
	}
	handler := controller.MustAction(func(c *controller.Context) error {
		id, err := c.PathParamInt("id")
		if err != nil {
			return err
		}
		tag, err := c.PathParamString("tag")
		if err != nil {
			return err
		}
		return c.JSON(200, fmt.Sprintf("%s:%d:%s", router.PathOperation(c.Request), id, tag))
	})
	if err := group.GET("/{id}", handler, router.RouteOptions{Name: "record.edit", Operation: "edit", Wildcard: "/grid/{grid...}"}); err != nil {
		t.Fatal(err)
	}
	if err := group.PATCH("/{id}", handler, router.RouteOptions{Name: "record.save", Operation: "edit", Wildcard: "/grid/{grid...}"}); err != nil {
		t.Fatal(err)
	}
	if err := r.GET("/tenant/{tenant}/lookup/{tail...}", handler, router.RouteOptions{Middleware: []router.Middleware{router.OperationPath("tail")}}); err != nil {
		t.Fatal(err)
	}
	h, err := r.Finalize()
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		method, path string
		status       int
	}{
		{"GET", "/records/grid/edit/id/123/tag/a%2Fb", 200},
		{"PATCH", "/records/grid/edit/id/123/tag/foo", 403},
		{"POST", "/records/grid/edit/id/123", 405},
		{"GET", "/records/grid/unknown", 404},
		{"GET", "/records/grid/edit?id=123", 400},
		{"GET", "/records/grid/edit/id", 400},
		{"GET", "/records/grid/edit/id/1/id/2", 400},
		{"GET", "/records/grid/edit/id/9999999999999999999999999999/tag/t", 400},
		{"GET", "/records/grid/edit/id/12.3/tag/t", 400},
		{"GET", "/tenant/acme/lookup/edit/id/123/tag/a%2Fb", 200},
		{"GET", "/tenant/acme/lookup/edit/tenant/other", 400},
	} {
		req := httptest.NewRequest(test.method, test.path, nil)
		req.Header.Set("Role", "reader")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != test.status || (w.Code == 200 && w.Body.String() != "\"edit:123:a/b\"\n" && w.Body.String() != "\"edit:123:a/b\"") {
			t.Errorf("%s %s: %d %q", test.method, test.path, w.Code, w.Body.String())
		}
	}
}
