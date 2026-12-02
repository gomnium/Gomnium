package grid

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gomnium/gomnium/orm"
	"github.com/google/uuid"
)

const (
	MaxFilters = 64
	MaxDepth   = 4
	MaxValues  = 100
	MaxText    = 512
	MaxSort    = 8
)

func (g *Grid) validateSort(order []Sort, allowed map[string]bool) error {
	if len(order) > MaxSort {
		return queryError("too many sort fields")
	}
	seen := map[string]bool{}
	for _, s := range order {
		idx, ok := g.byID[s.Field]
		if !ok {
			return queryError("unknown sort field")
		}
		f := g.fields[idx]
		if !f.Sortable || seen[s.Field] || !validDirection(s.Direction) || !slices.Contains(f.SortDirections, s.Direction) || s.Nulls != "" && !slices.Contains(f.NullOrders, s.Nulls) {
			return queryError("unsupported sort")
		}
		if mapped := g.sortMappings[s.Field]; mapped != "" {
			target := g.fields[g.byID[mapped]]
			if !target.Sortable || !slices.Contains(target.SortDirections, s.Direction) {
				return queryError("unsupported mapped sort direction")
			}
		}
		if allowed != nil && !allowed[s.Field] {
			return ErrDenied
		}
		seen[s.Field] = true
	}
	return nil
}
func (g *Grid) validateExpression(e *Expression, allowed map[string]bool) error {
	if e == nil {
		return nil
	}
	nodes := 0
	var visit func(Expression, int) error
	visit = func(e Expression, depth int) error {
		nodes++
		if nodes > MaxFilters || depth > MaxDepth {
			return queryError("filter limit")
		}
		branches := 0
		if e.And != nil {
			branches++
		}
		if e.Or != nil {
			branches++
		}
		if e.Field != "" {
			branches++
		}
		if branches != 1 {
			return queryError("invalid filter node")
		}
		if e.And != nil || e.Or != nil {
			if e.Operator != "" || len(e.Value) > 0 {
				return queryError("invalid filter group")
			}
			children := e.And
			if e.Or != nil {
				children = e.Or
			}
			if len(children) == 0 || len(children) > MaxFilters {
				return queryError("empty or oversized filter group")
			}
			for _, c := range children {
				if err := visit(c, depth+1); err != nil {
					return err
				}
			}
			return nil
		}
		idx, ok := g.byID[e.Field]
		if !ok {
			return queryError("unknown filter field")
		}
		f := g.fields[idx]
		if allowed != nil && !allowed[f.ID] {
			return ErrDenied
		}
		if !f.Filterable || !slices.Contains(f.FilterOperators, e.Operator) {
			return queryError("unsupported operator")
		}
		switch e.Operator {
		case IsNull, IsNotNull, IsEmpty, Exists, NotExists:
			if len(e.Value) > 0 {
				return queryError("operator takes no value")
			}
			return nil
		}
		vals, err := expressionValues(e)
		if err != nil {
			return err
		}
		for _, v := range vals {
			if err = validateValue(f, v); err != nil {
				return err
			}
		}
		return nil
	}
	return visit(*e, 1)
}
func expressionValues(e Expression) ([]json.RawMessage, error) {
	list := slices.Contains([]Operator{In, Between, ContainsAny, ContainsAll, HasAny, HasAll}, e.Operator)
	if list {
		var v []json.RawMessage
		if json.Unmarshal(e.Value, &v) != nil || len(v) == 0 || len(v) > MaxValues || e.Operator == Between && len(v) != 2 {
			return nil, queryError("invalid list/range")
		}
		return v, nil
	}
	if len(e.Value) == 0 || len(e.Value) > MaxText*4 {
		return nil, queryError("missing or oversized value")
	}
	return []json.RawMessage{e.Value}, nil
}

var decimalPattern = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?$`)

func validateValue(f Field, raw json.RawMessage) error {
	if len(raw) > MaxText*4 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return queryError("invalid typed value")
	}
	var v any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if d.Decode(&v) != nil {
		return queryError("invalid JSON value")
	}
	if d.Decode(new(any)) != io.EOF {
		return queryError("trailing value")
	}
	str, ok := v.(string)
	t := f.Type
	if t == Relation && f.Relation != nil {
		t = f.Relation.ValueType
	}
	bad := func() error { return queryError("invalid typed value") }
	switch t {
	case String, LongText:
		if !ok || !utf8.ValidString(str) || len(str) > MaxText || strings.ContainsRune(str, 0) {
			return bad()
		}
	case Enum, Set:
		if !ok || !slices.Contains(f.Values, str) {
			return bad()
		}
	case Integer:
		n, ok := v.(json.Number)
		if !ok || strings.ContainsAny(string(n), ".eE") {
			return bad()
		}
		if _, e := strconv.ParseInt(string(n), 10, 64); e != nil {
			if _, e = strconv.ParseUint(string(n), 10, 64); e != nil {
				return bad()
			}
		}
	case Float:
		n, ok := v.(json.Number)
		if !ok {
			return bad()
		}
		if _, e := strconv.ParseFloat(string(n), 64); e != nil {
			return bad()
		}
	case Decimal:
		if !ok || len(str) > 1002 || !decimalPattern.MatchString(str) {
			return bad()
		}
		r, valid := new(big.Rat).SetString(str)
		if !valid || r == nil {
			return bad()
		}
		parts := strings.Split(strings.TrimPrefix(str, "-"), ".")
		scale := 0
		if len(parts) == 2 {
			scale = len(parts[1])
		}
		if f.Precision > 0 && (len(strings.TrimLeft(parts[0], "0")) > f.Precision-f.Scale || scale > f.Scale) {
			return bad()
		}
	case Boolean:
		if _, ok := v.(bool); !ok {
			return bad()
		}
	case Date, Time, DateTime:
		layout := time.RFC3339Nano
		if t == Date {
			layout = "2006-01-02"
		}
		if t == Time {
			layout = "15:04:05"
		}
		if !ok {
			return bad()
		}
		if t == Date {
			if _, e := orm.ParseDate(str); e != nil {
				return bad()
			}
		}
		if t == Time {
			if _, e := orm.ParseTime(str); e != nil {
				return bad()
			}
		}
		if _, e := time.Parse(layout, str); e != nil {
			return bad()
		}
	case UUID:
		if !ok || len(str) != 36 {
			return bad()
		}
		if _, e := uuid.Parse(str); e != nil {
			return bad()
		}
	default:
		return fmt.Errorf("%w: type does not support filtering", ErrQuery)
	}
	return nil
}
