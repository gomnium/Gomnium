package controller_test

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/gomnium/gomnium/controller"
	"github.com/gomnium/gomnium/router"
)

func manifestMeta(id string) controller.Metadata {
	return controller.Metadata{ID: id, Title: id, SourceLanguage: "en"}
}

func TestManifestPreservesGuardsAndDeclaresBindings(t *testing.T) {
	r := newRouter(t)
	must(t, r.SetGuard(router.GuardFunc(func(req *http.Request, _ router.Route) (router.Identity, error) {
		if req.Header.Get("X-Actor") == "" {
			return router.Identity{}, router.ErrUnauthenticated
		}
		return router.Identity{Subject: req.Header.Get("X-Actor")}, nil
	})))
	group, err := r.SecureGroup("/api")
	must(t, err)
	checked := 0
	allowEditor := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			checked++
			id, ok := router.IdentityFrom(req)
			if !ok || id.Subject != "editor" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, req)
		})
	}
	manifest := controller.Manifest{
		{Metadata: manifestMeta("books"), Endpoints: controller.Endpoints{
			{ID: "edit", Label: "Edit book", Method: "PATCH", Path: "/books/{id}", Handler: noContent,
				Route: router.RouteOptions{PreviousPattern: "/items/{id}", Permissions: []string{"books:edit"}, Middleware: []router.Middleware{allowEditor}}},
		}},
		{Metadata: manifestMeta("authors"), Endpoints: controller.Endpoints{
			{ID: "edit", Label: "Edit author", Method: "PATCH", Path: "/authors/{id}", Handler: noContent,
				Route: router.RouteOptions{Name: "author.update", Middleware: []router.Middleware{allowEditor}}},
		}},
	}
	bindings, actions, err := manifest.Mount(r, group, controller.StrictJSON(0))
	must(t, err)
	if actions["books"]["edit"] == nil || actions["authors"]["edit"] == nil || actions["books"]["edit"] == actions["authors"]["edit"] {
		t.Fatal("missing or shared action")
	}
	// Another module may still register routes after the manifest mounts.
	must(t, r.GET("/live", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })))
	h, err := bindings.Finalize()
	must(t, err)
	book, err := r.RouteByName("books.edit")
	must(t, err)
	old := router.Route{Method: "PATCH", Pattern: "/api/items/{id}", Access: router.Secure}
	if book.Controller != "books" || book.EndpointPermission() != old.EndpointPermission() || !slices.Equal(book.Permissions, []string{"books:edit"}) {
		t.Fatal(book)
	}
	author, err := r.RouteByName("author.update")
	must(t, err)
	if author.Controller != "authors" {
		t.Fatal(author)
	}
	labels := map[string]string{}
	for _, d := range bindings.LocalizationDescriptors() {
		labels[d.Key] = d.Source.Other
	}
	if labels["controllers.books.actions.edit"] != "Edit book" || labels["controllers.authors.actions.edit"] != "Edit author" {
		t.Fatal(labels)
	}
	for _, tc := range []struct {
		actor          string
		status, checks int
	}{{"", 401, 0}, {"reader", 403, 1}, {"editor", 204, 2}} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("PATCH", "/api/books/1", nil)
		req.Header.Set("X-Actor", tc.actor)
		h.ServeHTTP(w, req)
		if w.Code != tc.status || checked != tc.checks {
			t.Fatalf("actor %q status %d checks %d", tc.actor, w.Code, checked)
		}
	}
}

func TestEndpointsStrictJSONAndLocalOverride(t *testing.T) {
	r := newRouter(t)
	decode := func(c *controller.Context) error {
		var input struct{ Name string }
		if err := c.DecodeJSON(&input); err != nil {
			return err
		}
		if input.Name == "" {
			return nil
		} // StrictResponse must reject a silent success.
		return c.NoContent(204)
	}
	es := controller.Endpoints{
		{ID: "large", Label: "Large", Method: "POST", Path: "/large", Handler: decode, Options: []controller.Option{controller.StrictJSON(128)}},
		{ID: "small", Label: "Small", Method: "POST", Path: "/small", Handler: decode, Options: []controller.Option{controller.StrictJSON(0)}},
	}
	b, _, err := es.Mount(r, nil, manifestMeta("forms"), controller.StrictJSON(16))
	must(t, err)
	h, err := b.Finalize()
	must(t, err)
	for _, tc := range []struct {
		path, body string
		status     int
	}{
		{"/small", `{"Name":"Ada"}`, 204},
		{"/small", `{"unknown":1}`, 400},
		{"/large", `{"Name":"Ada","unexpected":1}`, 400},
		{"/small", `{} {}`, 400},
		{"/small", `{}`, 500},
		{"/large", `{"Name":"oversized"}`, 204},
		{"/small", `{"Name":"oversized"}`, 413},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", tc.path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		h.ServeHTTP(w, req)
		if w.Code != tc.status {
			t.Fatalf("%s %s: got %d want %d", tc.path, tc.body, w.Code, tc.status)
		}
	}
}

func TestManifestRejectsInvalidDeclarations(t *testing.T) {
	endpoint := controller.Endpoint{ID: "view", Label: "View", Method: "GET", Path: "/one", Handler: noContent}
	def := controller.Definition{Metadata: manifestMeta("books"), Endpoints: controller.Endpoints{endpoint}}
	for _, m := range []controller.Manifest{
		{def, def},
		{{Metadata: def.Metadata, Endpoints: controller.Endpoints{endpoint, endpoint}}},
		{{Metadata: def.Metadata, Endpoints: controller.Endpoints{{ID: "missing", Label: "Missing", Method: "GET", Path: "/"}}}},
	} {
		b, actions, err := m.Mount(newRouter(t), nil)
		if err == nil || b != nil || actions != nil {
			t.Fatal("accepted invalid declaration")
		}
	}
	if _, _, err := def.Endpoints.Mount(newRouter(t), nil, def.Metadata, controller.StrictJSON(-1)); err == nil {
		t.Fatal("accepted negative body bound")
	}
}

func TestEndpointsUseNestedGroupNames(t *testing.T) {
	r := newRouter(t)
	v1 := scopedGroup(t, r)
	if v1.FullName("") != "" {
		t.Fatal("unnamed route acquired a group name")
	}
	es := controller.Endpoints{
		{ID: "view", Label: "View book", Method: "GET", Path: "/books/{id}", Handler: noContent},
		{ID: "list", Label: "Browse books", Method: "GET", Path: "/books", Handler: noContent, Route: router.RouteOptions{Name: "browse"}},
	}
	b, _, err := es.Mount(r, v1, manifestMeta("books"))
	must(t, err)
	_, err = b.Finalize()
	must(t, err)
	for _, name := range []string{"api.v1.books.view", "api.v1.browse"} {
		route, err := r.RouteByName(name)
		must(t, err)
		if route.Controller != "books" {
			t.Fatal(route)
		}
	}
}
