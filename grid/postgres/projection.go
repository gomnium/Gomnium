// Package postgres serves read-only PostgreSQL projections through Gomnium Grid.
package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/gomnium/gomnium/auth"
	pg "github.com/gomnium/gomnium/database/postgres"
	"github.com/gomnium/gomnium/grid"
)

// Projection reads only requested columns and pushes validated filters, sorting
// and paging to PostgreSQL. Supply a trusted application SELECT without a trailing
// semicolon. Request values can never supply an identifier or a SQL fragment.
type Projection struct {
	db          *sql.DB
	from        string
	fields      map[string]grid.Field
	description grid.Description
}

var identifier = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]*$`)

func NewProjection(db *sql.DB, selectSQL string, desc grid.Description) (*Projection, error) {
	if db == nil || selectSQL == "" || len(desc.Fields) == 0 {
		return nil, grid.ErrSource
	}
	src := &Projection{db: db, from: " FROM (" + selectSQL + ") projected", fields: map[string]grid.Field{}, description: desc}
	for _, f := range desc.Fields {
		if _, exists := src.fields[f.ID]; !identifier.MatchString(f.ID) || exists {
			return nil, grid.ErrSource
		}
		for _, op := range f.FilterOperators {
			switch op {
			case grid.Eq, grid.Ne, grid.GT, grid.GTE, grid.LT, grid.LTE, grid.Contains, grid.ContainsFold, grid.StartsWith, grid.EndsWith, grid.In, grid.IsNull, grid.IsNotNull, grid.Before, grid.After, grid.Between:
			default:
				return nil, grid.ErrSource
			}
		}
		src.fields[f.ID] = f
	}
	return src, nil
}
func (s *Projection) Describe() (grid.Description, error) { return s.description, nil }
func (s *Projection) column(id string) (string, error) {
	if _, ok := s.fields[id]; !ok {
		return "", grid.ErrQuery
	}
	return `projected."` + id + `"`, nil
}

type sqlFilter struct {
	args   []any
	source *Projection
}

func (s *sqlFilter) bind(value any) string {
	s.args = append(s.args, value)
	return "$" + strconv.Itoa(len(s.args))
}
func (s *sqlFilter) expression(e grid.Expression) (string, error) {
	if e.Field == "" {
		children, op := e.And, " AND "
		if len(e.Or) > 0 {
			children, op = e.Or, " OR "
		}
		if len(children) == 0 {
			return "", grid.ErrQuery
		}
		parts := make([]string, 0, len(children))
		for _, child := range children {
			part, err := s.expression(child)
			if err != nil {
				return "", err
			}
			parts = append(parts, part)
		}
		return "(" + strings.Join(parts, op) + ")", nil
	}
	column, err := s.source.column(e.Field)
	if err != nil {
		return "", err
	}
	field := s.source.fields[e.Field]
	// Force the driver's input format to text, then compare in the actual field type.
	// PostgreSQL binary encoders otherwise expect driver-specific date/UUID values.
	bind := func(raw json.RawMessage) (string, error) {
		decoder := json.NewDecoder(strings.NewReader(string(raw)))
		decoder.UseNumber()
		var value any
		if err := decoder.Decode(&value); err != nil {
			return "", grid.ErrQuery
		}
		var text string
		switch v := value.(type) {
		case string:
			text = v
		case json.Number:
			text = v.String()
		case bool:
			text = strconv.FormatBool(v)
		default:
			return "", grid.ErrQuery
		}
		param := s.bind(text) + "::text"
		switch field.Type {
		case grid.Integer, grid.Float, grid.Decimal:
			param += "::numeric"
		case grid.UUID:
			param += "::uuid"
		case grid.DateTime:
			param += "::timestamptz"
		case grid.Date:
			param += "::date"
		case grid.Time:
			param += "::time"
		case grid.Boolean:
			param += "::boolean"
		}
		return param, nil
	}
	if field.Type == grid.Enum {
		column += "::text"
	}
	switch e.Operator {
	case grid.IsNull:
		return column + " IS NULL", nil
	case grid.IsNotNull:
		return column + " IS NOT NULL", nil
	case grid.Between, grid.In:
		var list []json.RawMessage
		if err := json.Unmarshal(e.Value, &list); err != nil || len(list) == 0 || (e.Operator == grid.Between && len(list) != 2) {
			return "", grid.ErrQuery
		}
		params := make([]string, len(list))
		for i, raw := range list {
			params[i], err = bind(raw)
			if err != nil {
				return "", err
			}
		}
		if e.Operator == grid.Between {
			return column + " BETWEEN " + params[0] + " AND " + params[1], nil
		}
		return column + " IN (" + strings.Join(params, ",") + ")", nil
	}
	param, err := bind(e.Value)
	if err != nil {
		return "", err
	}
	switch e.Operator {
	case grid.ContainsFold:
		return "strpos(lower(" + column + "),lower(" + param + "))>0", nil
	case grid.Contains:
		return "strpos(" + column + "," + param + ")>0", nil
	case grid.StartsWith:
		return "starts_with(" + column + "," + param + ")", nil
	case grid.EndsWith:
		return "right(" + column + ",length(" + param + "))=" + param, nil
	case grid.Eq:
		return column + "=" + param, nil
	case grid.Ne:
		return column + "<>" + param, nil
	case grid.Before, grid.LT:
		return column + "<" + param, nil
	case grid.After, grid.GT:
		return column + ">" + param, nil
	case grid.LTE:
		return column + "<=" + param, nil
	case grid.GTE:
		return column + ">=" + param, nil
	default:
		return "", grid.ErrQuery
	}
}

func (s *sqlFilter) where(c grid.Criteria) (string, error) {
	if c.Filter == nil {
		return "", nil
	}
	predicate, err := s.expression(*c.Filter)
	return " WHERE " + predicate, err
}
func (s *Projection) Count(ctx context.Context, _ auth.Principal, c grid.Criteria) (int, error) {
	q := sqlFilter{source: s}
	where, err := q.where(c)
	if err != nil {
		return 0, err
	}
	var count int
	err = s.db.QueryRowContext(ctx, "SELECT count(*)"+s.from+where, q.args...).Scan(&count)
	return count, pg.SafeError(err)
}
func (s *Projection) Fetch(ctx context.Context, _ auth.Principal, c grid.Criteria) ([]grid.Row, error) {
	q := sqlFilter{source: s}
	where, err := q.where(c)
	if err != nil {
		return nil, err
	}
	fields := make([]string, 0, len(c.Fields))
	for _, field := range c.Fields {
		col, err := s.column(field)
		if err != nil {
			return nil, err
		}
		fields = append(fields, col)
	}
	order := []string{}
	sorted := map[string]bool{}
	for _, item := range append(slices.Clone(c.Sort), c.StableOrder...) {
		if sorted[item.Field] {
			continue
		}
		col, err := s.column(item.Field)
		if err != nil {
			return nil, err
		}
		if item.Direction == grid.Desc {
			col += " DESC"
		} else if item.Direction != grid.Asc {
			return nil, grid.ErrQuery
		}
		switch item.Nulls {
		case "first":
			col += " NULLS FIRST"
		case "last":
			col += " NULLS LAST"
		case "":
		default:
			return nil, grid.ErrQuery
		}
		order = append(order, col)
		sorted[item.Field] = true
	}
	if len(fields) == 0 || len(order) == 0 || c.Limit < 1 || c.Offset < 0 {
		return nil, grid.ErrQuery
	}
	sql := "SELECT row_to_json(page) FROM (SELECT " + strings.Join(fields, ",") + s.from + where + " ORDER BY " + strings.Join(order, ",") + " LIMIT " + q.bind(c.Limit) + " OFFSET " + q.bind(c.Offset) + ") page"
	rows, err := s.db.QueryContext(ctx, sql, q.args...)
	if err != nil {
		return nil, pg.SafeError(err)
	}
	defer rows.Close()
	result := []grid.Row{}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, pg.SafeError(err)
		}
		var row grid.Row
		decoder := json.NewDecoder(strings.NewReader(raw))
		decoder.UseNumber()
		if err := decoder.Decode(&row); err != nil {
			return nil, grid.ErrSource
		}
		result = append(result, row)
	}
	return result, pg.SafeError(rows.Err())
}
