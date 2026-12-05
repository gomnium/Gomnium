package grid

import (
	"github.com/gomnium/gomnium/controller"
	"github.com/gomnium/gomnium/router"
)

// KeyFormat reports the encoding of authorized public keys. It never
// publishes field names, private identity dependencies or row values.
func (g *Grid) KeyFormat() (id, format string, types []string) {
	id = g.presentation.ID
	if g.identity == nil {
		return
	}
	if g.identity.Resolve != nil {
		return id, "raw", nil
	}
	for _, field := range g.identity.Fields {
		types = append(types, string(g.fields[g.byID[field]].Type))
	}
	return id, "g1", types
}

// Endpoint constructs a standard named operation beneath the caller's group.
// Logical paths preserve endpoint identity. The caller supplies the guards.
func Endpoint(owner, action, label, method, path string, fn controller.Func, options router.RouteOptions) controller.Endpoint {
	options.Grid = owner
	options.Wildcard = "/" + owner + "/grid/{grid...}"
	options.Operation = action
	switch action {
	case "details", "edit", "delete":
		options.Operation = "record"
	}
	return controller.Endpoint{ID: action, Label: label, Method: method, Path: path, Handler: fn, Route: options}
}

// ReadController implements the standard Grid read protocol. Details can
// return domain-specific records, so its route security is supplied separately.
type ReadController interface {
	List(*controller.Context) error
	Details(*controller.Context) error
	Schema(*controller.Context) error
	Query(*controller.Context) error
}

func ReadEndpoints(id string, c ReadController, read, details router.RouteOptions) controller.Endpoints {
	return controller.Endpoints{
		Endpoint(id, "list", "List", "GET", "/"+id, c.List, read),
		Endpoint(id, "details", "Details", "GET", "/"+id+"/{id}", c.Details, details),
		Endpoint(id, "schema", "Grid schema", "GET", "/grids/"+id+"/schema", c.Schema, read),
		Endpoint(id, "query", "Query", "POST", "/grids/"+id+"/query", c.Query, read),
	}
}
