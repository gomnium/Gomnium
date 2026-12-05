package grid

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/middleware/authentication"
	"github.com/gomnium/gomnium/controller"
)

func principal(c *controller.Context) auth.Principal {
	if p, ok := authentication.From(c.Request); ok {
		return p
	}
	return auth.Principal{}
}

// HTTPError uses Controller's safe problem mechanism; internal source errors
// remain private causes. Applications may replace these helpers entirely.
func HTTPError(err error) error {
	if err == nil {
		return nil
	}
	var required *RequiredFieldError
	status := 500
	code := "grid_source"
	if errors.Is(err, ErrDenied) {
		status = 403
		code = "grid_denied"
	} else if errors.Is(err, ErrQuery) {
		status = 400
		code = "grid_query"
	} else if errors.Is(err, ErrInput) {
		status, code = 422, "invalid_fields"
	} else if errors.Is(err, ErrAssignment) {
		status, code = 422, "invalid_relation"
	} else if errors.As(err, &required) {
		return &controller.HTTPError{Status: 422, Code: "required_field", Message: required.Error(), Cause: err}
	}
	return &controller.HTTPError{Status: status, Code: code, Cause: err}
}

// OperationSchemaAction serves a single view from /schema or /schema/view/{view}.
func (g *Grid) OperationSchemaAction(c *controller.Context) error {
	view := View(c.Request.PathValue("view"))
	if view == "" {
		view = Table
	}
	return g.ViewSchemaAction(c, view)
}

func (g *Grid) SchemaAction(c *controller.Context) error {
	c.Writer.Header().Set("Cache-Control", "no-store")
	s, e := g.Schema(c.Request.Context(), principal(c))
	if e != nil {
		return HTTPError(e)
	}
	return c.JSON(200, s)
}

// ViewSchemaAction returns the fields used by one already-authorized view.
func (g *Grid) ViewSchemaAction(c *controller.Context, view View) error {
	c.Writer.Header().Set("Cache-Control", "no-store")
	s, err := g.SchemaForView(c.Request.Context(), principal(c), view)
	if err != nil {
		return HTTPError(err)
	}
	return c.JSON(200, s)
}
func (g *Grid) QueryAction(c *controller.Context) error {
	c.Writer.Header().Set("Cache-Control", "no-store")
	var r Request
	if e := c.DecodeJSON(&r); e != nil {
		return e
	}
	p, e := g.Query(c.Request.Context(), principal(c), r)
	if e != nil {
		return HTTPError(e)
	}
	return c.JSON(200, p)
}

// ListAction is the optional GET convenience. Complex filters use QueryAction.
func (g *Grid) ListAction(c *controller.Context) error {
	c.Writer.Header().Set("Cache-Control", "no-store")
	q := c.Request.URL.Query()
	for key, v := range q {
		if len(v) != 1 || !strings.Contains("|page|pageSize|sort|q|", "|"+key+"|") {
			return HTTPError(ErrQuery)
		}
	}
	r := Request{Search: q.Get("q")}
	for _, v := range []struct {
		k string
		n *int
	}{{"page", &r.Page}, {"pageSize", &r.PageSize}} {
		if raw, ok := q[v.k]; ok {
			n, e := strconv.Atoi(raw[0])
			if e != nil || n < 1 {
				return HTTPError(ErrQuery)
			}
			*v.n = n
		}
	}
	if raw := q.Get("sort"); raw != "" {
		for _, field := range strings.Split(raw, ",") {
			d := Asc
			if strings.HasPrefix(field, "-") {
				d = Desc
				field = field[1:]
			}
			r.Sort = append(r.Sort, Sort{Field: field, Direction: d})
		}
	}
	p, e := g.Query(c.Request.Context(), principal(c), r)
	if e != nil {
		return HTTPError(e)
	}
	return c.JSON(http.StatusOK, p)
}

// UnmarshalJSON rejects unknown query/AST properties even when the surrounding
// Controller uses permissive decoding for its other application DTOs.
func (r *Request) UnmarshalJSON(data []byte) error {
	type wire Request
	var v wire
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&v); err != nil {
		return err
	}
	*r = Request(v)
	return nil
}

// OptionsAction uses the same trusted Auth middleware principal as the table
// helpers. Field is server-authored; no identity or permission claims are bound
// from the query. Missing middleware is anonymous and cannot elevate access.
func (g *Grid) OptionsAction(c *controller.Context, field string) error {
	c.Writer.Header().Set("Cache-Control", "no-store")
	var r OptionsRequest
	if err := c.DecodeJSON(&r); err != nil {
		return err
	}
	page, err := g.Options(c.Request.Context(), principal(c), field, r)
	if err != nil {
		return HTTPError(err)
	}
	return c.JSON(http.StatusOK, page)
}
