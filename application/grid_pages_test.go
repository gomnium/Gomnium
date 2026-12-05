package application

import (
	"github.com/gomnium/gomnium/router"
	"testing"
)

func TestGridPageUsesMountedBindings(t *testing.T) {
	const wildcard = "/api/directory/staff/grid/{grid...}"
	routes := []router.Route{
		{Grid: "staff", Wildcard: wildcard, Operation: "schema", Method: "GET"},
		{Grid: "staff", Wildcard: wildcard, Operation: "query", Method: "POST"},
		{Grid: "staff", Wildcard: wildcard, Operation: "record", Method: "GET", Pattern: "/api/staff/{id}", Name: "staff.details"},
		{Grid: "other", Wildcard: "/api/other/{grid...}", Operation: "schema", Method: "GET"},
	}
	plain := standardGridPages(routes, nil)
	if len(plain) != 1 || plain[0].GridResource.ViewSchemas || len(plain[0].GridResource.Routes) != 0 {
		t.Fatal(plain)
	}
	r := Registry{enabled: []Plugin{{Entry: Entry{ID: "dir", API: 1}, Pages: []Page{{ID: "people", Grid: "staff"}}}}}
	if err := r.RegisterGridViews("staff", "g1", []string{"integer"}); err != nil {
		t.Fatal(err)
	}
	if err := r.RegisterGridViews("staff", "raw", nil); err == nil {
		t.Fatal("duplicate")
	}
	r.gridPages = standardGridPages(routes, r.gridViews)
	pages := r.Pages()["dir"]
	pages[0].GridResource.Routes["staff.details"].KeyTypes[0] = "uuid"
	pages = r.Pages()[StandalonePages]
	if !pages[0].GridResource.ViewSchemas || pages[0].GridResource.Routes["staff.details"].KeyTypes[0] != "integer" {
		t.Fatal(pages)
	}
	if len(pages) != 1 || pages[0].ID != "grid:staff" {
		t.Fatalf("unexpected pages: %+v", pages)
	}
	resource := pages[0].GridResource
	if resource.Base != "/api/directory/staff/grid" || resource.Detail != "staff.details" || resource.Routes[resource.Detail].Keys[0] != "id" {
		t.Fatalf("unexpected descriptor: %+v", resource)
	}
}
