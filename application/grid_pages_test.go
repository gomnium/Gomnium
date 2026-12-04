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
	pages := standardGridPages(routes)
	if len(pages) != 1 || pages[0].ID != "grid:staff" {
		t.Fatalf("unexpected pages: %+v", pages)
	}
	resource := pages[0].GridResource
	if resource.Base != "/api/directory/staff/grid" || resource.Detail != "staff.details" || resource.Routes[resource.Detail].Keys[0] != "id" {
		t.Fatalf("unexpected descriptor: %+v", resource)
	}
}
