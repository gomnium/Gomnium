package application

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/gomnium/gomnium/router"
)

// GridResource describes the standard schema/query transport of a mounted grid.
type GridResource struct {
	KeyFormat   string                 `json:"keyFormat,omitempty"`
	ViewSchemas bool                   `json:"viewSchemas"`
	Base        string                 `json:"base"`
	Routes      map[string]GridBinding `json:"routes"`
	Detail      string                 `json:"detail,omitempty"`
}

type GridBinding struct {
	KeyTypes  []string `json:"keyTypes,omitempty"`
	Method    string   `json:"method"`
	Operation string   `json:"operation"`
	Keys      []string `json:"keys,omitempty"`
}

type gridViews struct {
	format string
	types  []string
}

// RegisterGridViews opts a compatible grid into standard view schemas and
// actions before mount finishes. Other discoverable grids are table-only.
func (r *Registry) RegisterGridViews(id, format string, types []string) error {
	if id == "" || (format != "" && format != "raw" && format != "g1") || (format == "g1") != (len(types) > 0) || len(types) > 8 {
		return fmt.Errorf("invalid key format for grid %q", id)
	}
	for _, t := range types {
		switch t {
		case "integer", "uuid", "enum", "string":
		default:
			return fmt.Errorf("unsupported key type for grid %q", id)
		}
	}
	if r.gridViews == nil {
		r.gridViews = map[string]gridViews{}
	}
	if _, ok := r.gridViews[id]; ok {
		return fmt.Errorf("duplicate view registration for grid %q", id)
	}
	r.gridViews[id] = gridViews{format, slices.Clone(types)}
	return nil
}

func (g *GridResource) clone() *GridResource {
	if g == nil {
		return nil
	}
	result := *g
	result.Routes = maps.Clone(g.Routes)
	for k, v := range result.Routes {
		v.Keys = slices.Clone(v.Keys)
		v.KeyTypes = slices.Clone(v.KeyTypes)
		result.Routes[k] = v
	}
	return &result
}

func standardGridPages(routes []router.Route, views map[string]gridViews) []Page {
	resources := map[string]*GridResource{}
	for _, r := range routes {
		base, ok := strings.CutSuffix(r.Wildcard, "/{grid...}")
		if ok && r.Grid != "" && r.Method == "GET" && r.Operation == "schema" {
			v, supported := views[r.Grid]
			resources[r.Grid] = &GridResource{Base: base, ViewSchemas: supported, KeyFormat: v.format, Routes: map[string]GridBinding{}}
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
		if !resource.ViewSchemas || r.Name == "" || r.Operation == "" {
			continue
		}
		binding := GridBinding{Method: r.Method, Operation: r.Operation}
		for _, segment := range strings.Split(r.Pattern, "/") {
			if strings.HasPrefix(segment, "{") && strings.HasSuffix(segment, "}") {
				binding.Keys = append(binding.Keys, strings.Trim(segment, "{}"))
			}
		}
		if len(binding.Keys) > 0 {
			v := views[r.Grid]
			if v.format == "" || v.format == "raw" && len(binding.Keys) != 1 || v.format == "g1" && len(binding.Keys) != len(v.types) {
				continue
			}
			binding.KeyTypes = slices.Clone(v.types)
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
