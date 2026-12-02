package grid_test

import (
	"context"
	"encoding/csv"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/middleware/authentication"
	"github.com/gomnium/gomnium/controller"
	"github.com/gomnium/gomnium/grid"
	"github.com/gomnium/gomnium/grid/internal/testing/models"
	"github.com/gomnium/gomnium/router"
	"github.com/gomnium/gomnium/router/stdlib"
)

func ExampleOrm() {
	db, mock, err := sqlmock.New()
	if err != nil {
		panic(err)
	}
	defer db.Close()
	client, err := models.NewClient(db, "postgres")
	if err != nil {
		panic(err)
	}
	source, err := grid.Orm[models.Employee](client)
	if err != nil {
		panic(err)
	}
	employees, err := grid.New(grid.Config{ID: "employees", Title: "Employees", TitleKey: "models.employee.title", Policy: grid.PublicPolicy{Fields: []string{"id", "first_name", "status"}}, Fields: []grid.FieldOptions{{ID: "first_name", DefaultSort: &grid.DefaultSort{Direction: grid.Asc, Priority: 1}}}}, source)
	if err != nil {
		panic(err)
	}
	mock.ExpectQuery(`SELECT COUNT`).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(237))
	mock.ExpectQuery(`SELECT .*LIMIT 26 OFFSET 25`).WillReturnRows(sqlmock.NewRows([]string{"id", "first_name", "status"}).AddRow(42, "Anna", "active"))
	schema, err := employees.Schema(context.Background(), auth.Principal{})
	if err != nil {
		panic(err)
	}
	page, err := employees.Query(context.Background(), auth.Principal{}, grid.Request{Page: 2})
	if err != nil {
		panic(err)
	}
	fmt.Println(schema.Version, schema.Grid.ID, schema.Columns)
	fmt.Println(page.Pagination.Page, *page.Pagination.TotalRows, *page.Pagination.TotalPages)
	fmt.Println(page.Rows[0].Values["first_name"])
	if err = mock.ExpectationsWereMet(); err != nil {
		panic(err)
	}
	// Output:
	// 1 employees [id first_name status]
	// 2 237 10
	// Anna
}

// Application CSV code is independent of Grid; Grid has no export formatter.
type csvRenderer struct{}

func (csvRenderer) Render(w http.ResponseWriter, r *http.Request, status int, data any) error {
	page, ok := data.(grid.Page)
	if !ok {
		return fmt.Errorf("CSV expects a Grid page")
	}
	if err := r.Context().Err(); err != nil {
		return err
	}
	columns := []string{}
	if len(page.Rows) > 0 {
		for key := range page.Rows[0].Values {
			columns = append(columns, key)
		}
	}
	slices.Sort(columns)
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.WriteHeader(status)
	writer := csv.NewWriter(w)
	if err := writer.Write(columns); err != nil {
		return err
	}
	for _, row := range page.Rows {
		if err := r.Context().Err(); err != nil {
			return err
		}
		values := []string{}
		for _, key := range columns {
			values = append(values, fmt.Sprint(row.Values[key]))
		}
		if err := writer.Write(values); err != nil {
			return err
		}
	}
	writer.Flush()
	return writer.Error()
}

// buildEmployeeAPI illustrates validated actions without implicit endpoints. The
// supplied source and policy belong to the application. Edit/Delete handlers
// must independently enforce Auth/RBAC, CSRF and business rules when executed.
func buildEmployeeAPI(source grid.Source, policy grid.Policy, edit, remove controller.Func) (http.Handler, error) {
	r, err := router.New("stdlib", stdlib.Options{})
	if err != nil {
		return nil, err
	}
	var employees *grid.Grid
	descriptor, err := controller.NewDescriptor(controller.Metadata{ID: "employees", Title: "Employees", SourceLanguage: "en", Actions: []controller.ActionMetadata{{ID: "edit", Label: "Edit", RouteNames: []string{"employees.edit"}}, {ID: "delete", Label: "Delete", RouteNames: []string{"employees.delete"}}, {ID: "export", Label: "Export", RouteNames: []string{"employees.export"}}}})
	if err != nil {
		return nil, err
	}
	bindings, err := controller.NewBindings(r, descriptor)
	if err != nil {
		return nil, err
	}
	editBinding, err := bindings.Bind("employees", "edit", edit)
	if err != nil {
		return nil, err
	}
	if err = editBinding.Handle(nil, "POST", "/employees/{id}/edit", router.RouteOptions{Name: "employees.edit"}); err != nil {
		return nil, err
	}
	deleteBinding, err := bindings.Bind("employees", "delete", remove)
	if err != nil {
		return nil, err
	}
	if err = deleteBinding.Handle(nil, "DELETE", "/employees/{id}", router.RouteOptions{Name: "employees.delete"}); err != nil {
		return nil, err
	}
	exportBinding, err := bindings.Bind("employees", "export", func(c *controller.Context) error {
		p, _ := authentication.From(c.Request)
		var request grid.Request
		if err := c.DecodeJSON(&request); err != nil {
			return err
		}
		page, err := employees.ExportPage(c.Request.Context(), p, request)
		if err != nil {
			return grid.HTTPError(err)
		}
		return c.Render(200, page)
	}, controller.WithRenderer(csvRenderer{}))
	if err != nil {
		return nil, err
	}
	if err = exportBinding.Handle(nil, "POST", "/employees/export", router.RouteOptions{Name: "employees.export"}); err != nil {
		return nil, err
	}
	if err = r.GET("/employees/schema", controller.Action(func(c *controller.Context) error { return employees.SchemaAction(c) })); err != nil {
		return nil, err
	}
	if err = r.POST("/employees/query", controller.Action(func(c *controller.Context) error { return employees.QueryAction(c) })); err != nil {
		return nil, err
	}
	handler, err := bindings.Finalize()
	if err != nil {
		return nil, err
	}
	employees, err = grid.New(grid.Config{ID: "employees", Identity: &grid.Identity{}, Policy: policy, Actions: []grid.Action{
		{ID: "edit", Placement: grid.RowPlacement, Enabled: true, Binding: editBinding, Route: "employees.edit", Fields: []string{"status"}, DisabledReasonKey: "employees.archived", CanExecute: func(_ context.Context, _ auth.Principal, _ string, row grid.Row) (grid.Availability, error) {
			return grid.Availability{Enabled: row["status"] != "archived"}, nil
		}},
		{ID: "delete", Placement: grid.RowPlacement, Enabled: false, HideUnavailable: true, Binding: deleteBinding, Route: "employees.delete"},
		{ID: "export", Placement: grid.Toolbar, Export: true, Enabled: true, Binding: exportBinding, Route: "employees.export"},
	}}, source)
	if err != nil {
		return nil, err
	}
	return handler, nil
}
func ExampleAction() {
	// A public query-only application Source. Real applications inject their own
	// authenticated policy and independently protected business action handlers.
	handler, err := buildEmployeeAPI(emptySource{}, grid.PublicPolicy{Fields: []string{"id", "status"}}, func(c *controller.Context) error { return &controller.HTTPError{Status: 403, Code: "denied"} }, func(c *controller.Context) error { return &controller.HTTPError{Status: 403, Code: "denied"} })
	if err != nil {
		panic(err)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("GET", "/employees/schema", nil))
	fmt.Println(w.Code)
	// Output: 200
}

type emptySource struct{}

func (emptySource) Describe() (grid.Description, error) {
	return grid.Description{Fields: []grid.Field{{ID: "id", Type: grid.Integer, Primary: true, Unique: true, Sortable: true}, {ID: "status", Type: grid.String}}}, nil
}
func (emptySource) Fetch(context.Context, auth.Principal, grid.Criteria) ([]grid.Row, error) {
	return nil, nil
}
