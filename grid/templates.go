package grid

import (
	"context"
	"errors"
	"github.com/gomnium/gomnium/auth"
	"slices"
)

// Template is serializable UI/query state, never authority. Persistence and
// ownership belong to an optional application PresetStore, not Grid v1.
type Template struct {
	Version       string   `json:"version"`
	GridID        string   `json:"gridId"`
	Name          string   `json:"name"`
	SchemaVersion string   `json:"schemaVersion"`
	Query         Request  `json:"query"`
	Columns       []string `json:"columns"`
	GroupBy       []string `json:"groupBy,omitempty"`
}

// TemplateError identifies safe compatibility failures without revealing private
// schema or authorization state. Conditions are never rewritten or dropped.
type TemplateError struct {
	Code  string `json:"code"`
	cause error
}

func (e *TemplateError) Error() string { return "grid: template " + e.Code }
func (e *TemplateError) Unwrap() error { return e.cause }
func templateError(code string, cause error) error {
	return &TemplateError{Code: code, cause: errors.Join(ErrQuery, cause)}
}

// ApplyTemplate revalidates against current permissions/schema on every use.
// Exact schema hashes fail closed on drift, including revoked permissions.
func (g *Grid) ApplyTemplate(ctx context.Context, p auth.Principal, t Template) (Page, error) {
	ctx = authorizationContext(ctx, p)
	s, err := g.schemaAuthorized(ctx, p)
	if err != nil {
		return Page{}, err
	}
	if t.Version != Version || t.GridID != g.presentation.ID || len(t.Name) == 0 || len(t.Name) > 128 || len(t.GroupBy) > 0 {
		return Page{}, templateError("invalid_template", nil)
	}
	seen := map[string]bool{}
	for _, id := range t.Columns {
		if !slices.Contains(s.Columns, id) || seen[id] {
			return Page{}, templateError("column_unavailable", ErrDenied)
		}
		seen[id] = true
	}
	// Check current types, vocabularies, operators and permissions before reporting
	// a hash mismatch. Each rejection remains safe for unavailable/private fields.
	perms, err := g.permissions(ctx, p)
	if err != nil {
		return Page{}, err
	}
	if err = g.validateExpression(t.Query.Filters, perms.filter); err != nil {
		return Page{}, templateError("filter_incompatible", err)
	}
	if err = g.validateSort(t.Query.Sort, perms.sort); err != nil {
		return Page{}, templateError("sort_incompatible", err)
	}
	if t.SchemaVersion != s.SchemaVersion {
		return Page{}, templateError("schema_changed", nil)
	}
	page, err := g.queryAuthorized(ctx, p, t.Query, Table)
	if err != nil {
		return Page{}, err
	}
	if t.Columns != nil {
		page.Columns = slices.Clone(t.Columns)
		for i := range page.Rows {
			for id := range page.Rows[i].Values {
				if !seen[id] {
					delete(page.Rows[i].Values, id)
				}
			}
		}
	}
	return page, nil
}
