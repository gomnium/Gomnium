package application

import (
	"maps"
	"slices"
	"strings"

	"github.com/gomnium/gomnium/router"
)

// GridResource describes the standard schema/query transport of a mounted grid.
type GridResource struct {
	Base   string                 `json:"base"`
	Routes map[string]GridBinding `json:"routes"`
	Detail string                 `json:"detail,omitempty"`
}

type GridBinding struct {
	Method    string   `json:"method"`
	Operation string   `json:"operation"`
	Keys      []string `json:"keys,omitempty"`
}

func standardGridPages(routes []router.Route) []Page {
	resources := map[string]*GridResource{}
	for _, r := range routes {
		base, ok := strings.CutSuffix(r.Wildcard, "/{grid...}")
		if ok && r.Grid != "" && r.Method == "GET" && r.Operation == "schema" {
			resources[r.Grid] = &GridResource{Base: base, Routes: map[string]GridBinding{}}
		}
	}
	query := map[string]bool{}
	for _, r := range routes {
		resource := resources[r.Grid]
		if resource == nil || r.Wildcard != resource.Base+"/{grid...}" {
			continue
		}
		if r.Operation == "query" && r.Method == "POST" {
			query[r.Grid] = true
		}
		if r.Name == "" || r.Operation == "" {
			continue
		}
		binding := GridBinding{Method: r.Method, Operation: r.Operation}
		for _, segment := range strings.Split(r.Pattern, "/") {
			if strings.HasPrefix(segment, "{") && strings.HasSuffix(segment, "}") {
				binding.Keys = append(binding.Keys, strings.Trim(segment, "{}"))
			}
		}
		resource.Routes[r.Name] = binding
		if r.Operation == "record" && r.Method == "GET" {
			resource.Detail = r.Name
		}
	}
	pages := []Page{}
	for _, id := range slices.Sorted(maps.Keys(query)) {
		pages = append(pages, Page{ID: "grid:" + id, Grid: id, Title: id, GridResource: resources[id]})
	}
	return pages
}
