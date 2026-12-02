package controller_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/middleware/authentication"
	authorization "github.com/gomnium/gomnium/auth/middleware/rbac"
	"github.com/gomnium/gomnium/auth/rbac"
	"github.com/gomnium/gomnium/auth/session"
	"github.com/gomnium/gomnium/controller"
	"github.com/gomnium/gomnium/router"
	"github.com/gomnium/gomnium/router/stdlib"
)

type Employee struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type EmployeeService interface {
	All(context.Context) ([]Employee, error)
	Find(context.Context, string) (Employee, error)
}
type EmployeeController struct{ Service EmployeeService }

func (c *EmployeeController) List(ctx *controller.Context) error {
	employees, err := c.Service.All(ctx.Request.Context())
	if err != nil {
		return err
	}
	return ctx.Render(http.StatusOK, employees)
}
func (c *EmployeeController) Detail(ctx *controller.Context) error {
	employee, err := c.Service.Find(ctx.Request.Context(), ctx.Request.PathValue("id"))
	if err != nil {
		return err
	}
	return ctx.JSON(http.StatusOK, employee)
}
func (c *EmployeeController) Export(ctx *controller.Context) error {
	employees, err := c.Service.All(ctx.Request.Context())
	if err != nil {
		return err
	}
	rows := [][]string{{"id", "name"}}
	for _, employee := range employees {
		rows = append(rows, []string{employee.ID, employee.Name})
	}
	return ctx.Render(200, rows)
}

type employeeService struct{}

func (employeeService) All(context.Context) ([]Employee, error) { return []Employee{{"1", "Ada"}}, nil }
func (employeeService) Find(context.Context, string) (Employee, error) {
	return Employee{"1", "Ada"}, nil
}

func ExampleAction() {
	employees := &EmployeeController{Service: employeeService{}}
	r, err := router.New("stdlib", stdlib.Options{})
	if err != nil {
		panic(err)
	}
	if err = r.GET("/employees", controller.Action(employees.List)); err != nil {
		panic(err)
	}
	if err = r.GET("/employees/{id}", controller.Action(employees.Detail)); err != nil {
		panic(err)
	}
	if err = r.GET("/employees/export", controller.Action(employees.Export, controller.WithRenderer(&csvRenderer{}))); err != nil {
		panic(err)
	}
	handler, err := r.Finalize()
	if err != nil {
		panic(err)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("GET", "/employees/1", nil))
	fmt.Println(w.Code, w.Body.String())
	// Output: 200 {"id":"1","name":"Ada"}
}

// Compile-checked dependency-injected Auth/SCS/RBAC setup; no implicit grants,
// pools, sessions or services are constructed by Controller.
func protectedEmployees(service *auth.Service, sessions *session.Manager, authorizer *rbac.Authorizer, employees *EmployeeController) (http.Handler, error) {
	aa, err := authentication.New(service, sessions)
	if err != nil {
		return nil, err
	}
	permissions, err := authorization.New(authorizer)
	if err != nil {
		return nil, err
	}
	r, err := router.New("stdlib", stdlib.Options{})
	if err != nil {
		return nil, err
	}
	if err = r.Use(aa.Middleware); err != nil {
		return nil, err
	}
	if err = r.SetGuard(aa); err != nil {
		return nil, err
	}
	api, err := r.SecureGroup("/api")
	if err != nil {
		return nil, err
	}
	v1, err := api.Group("/v1")
	if err != nil {
		return nil, err
	}
	if err = v1.GET("/employees", controller.Action(employees.List), router.RouteOptions{
		Name: "employees.list", Middleware: []router.Middleware{permissions.Require("employees:read")},
	}); err != nil {
		return nil, err
	}
	compiled, err := r.Finalize()
	if err != nil {
		return nil, err
	}
	return sessions.Middleware(compiled), nil
}

func ExampleBindings() {
	employees := &EmployeeController{Service: employeeService{}}
	descriptor, err := controller.NewDescriptor(controller.Metadata{
		ID: "employees", SourceLanguage: "en", Title: "Employees",
		Actions: []controller.ActionMetadata{{ID: "list", Label: "List", RouteNames: []string{"employees.list"}}},
	})
	if err != nil {
		panic(err)
	}
	r, err := router.New("stdlib", stdlib.Options{})
	if err != nil {
		panic(err)
	}
	bindings, err := controller.NewBindings(r, descriptor)
	if err != nil {
		panic(err)
	}
	list, err := bindings.Bind("employees", "list", employees.List)
	if err != nil {
		panic(err)
	}
	if err = list.Handle(nil, http.MethodGet, "/employees", router.RouteOptions{Name: "employees.list"}); err != nil {
		panic(err)
	}
	handler, err := bindings.Finalize()
	if err != nil {
		panic(err)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("GET", "/employees", nil))
	fmt.Println(w.Code, w.Body.String())
	// Output: 200 [{"id":"1","name":"Ada"}]
}
