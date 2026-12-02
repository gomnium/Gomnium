package controller_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"github.com/gomnium/gomnium/controller"
	"github.com/gomnium/gomnium/locale"
	"github.com/gomnium/gomnium/router"
	"github.com/gomnium/gomnium/router/stdlib"
)

func newRouter(t *testing.T) *router.Router {
	t.Helper()
	r, err := router.New("stdlib", stdlib.Options{})
	must(t, err)
	return r
}
func bindingDescriptor(t *testing.T) *controller.Descriptor {
	t.Helper()
	d, err := controller.NewDescriptor(controller.Metadata{ID: "employees", Title: "Employees", SourceLanguage: "en", Public: true, Actions: []controller.ActionMetadata{
		{ID: "list", Label: "List", Public: true, RouteNames: []string{"api.v1.employees.list", "api.v1.employees.search"}},
		{ID: "delete", Label: "Delete", RouteNames: []string{"api.v1.employees.delete"}},
	}})
	must(t, err)
	return d
}
func noContent(c *controller.Context) error { return c.NoContent(204) }
func scopedGroup(t *testing.T, r *router.Router) *router.Group {
	t.Helper()
	api, err := r.Group("/api", router.GroupOptions{NamePrefix: "api"})
	must(t, err)
	v1, err := api.Group("/v1", router.GroupOptions{NamePrefix: "v1"})
	must(t, err)
	return v1
}
func TestBoundActionsAndFinalizedMetadata(t *testing.T) {
	r := newRouter(t)
	d := bindingDescriptor(t)
	v1 := scopedGroup(t, r)
	app, err := controller.New(controller.Options{Renderer: &csvRenderer{}, StrictResponse: true})
	must(t, err)
	bindings, err := app.NewBindings(r, d)
	must(t, err)
	originalInputs := d.Metadata()
	originalInputs.Actions[0].RouteNames[0] = "changed"
	list, err := bindings.Bind("employees", "list", func(c *controller.Context) error {
		got, id := c.Metadata()
		if got != d || id != "list" {
			t.Error("bound action metadata mismatch", id)
		}
		return c.Render(200, [][]string{{c.Request.PathValue("id")}})
	})
	must(t, err)
	deleted, err := bindings.Bind("employees", "delete", noContent)
	must(t, err)
	options := router.RouteOptions{Name: "employees.list", Tags: []string{"private-inspection"}}
	must(t, list.Handle(v1, "GET", "/employees/{id}", options))
	options.Tags[0] = "changed"
	must(t, list.Handle(v1, "POST", "/employees/search", router.RouteOptions{Name: "employees.search"}))
	must(t, deleted.Handle(v1, "DELETE", "/employees/{id}", router.RouteOptions{Name: "employees.delete"}))
	// The same stable action cannot be rebound to a different function.
	if _, err = bindings.Bind("employees", "list", func(c *controller.Context) error { return c.Text(200, "wrong") }); !errors.Is(err, controller.ErrConfiguration) {
		t.Fatal(err)
	}
	h, err := bindings.Finalize()
	must(t, err)
	same, err := bindings.Finalize()
	must(t, err)
	if same == nil {
		t.Fatal("finalized handler lost")
	}
	if _, err = bindings.Bind("employees", "delete", noContent); !errors.Is(err, controller.ErrFinalized) {
		t.Fatal(err)
	}
	if err = list.Handle(v1, "GET", "/late", router.RouteOptions{Name: "late"}); !errors.Is(err, controller.ErrFinalized) {
		t.Fatal(err)
	}
	routes, err := d.Routes(r)
	must(t, err)
	if len(routes) != 3 || !slices.Equal(routes[0].Route.Tags, []string{"private-inspection"}) {
		t.Fatal(routes)
	}
	routes[0].Route.Tags[0] = "changed"
	again, err := d.Routes(r)
	must(t, err)
	if again[0].Route.Tags[0] != "private-inspection" {
		t.Fatal("mutable associations")
	}
	var wg sync.WaitGroup
	for i := range 24 {
		wg.Go(func() {
			path := fmt.Sprintf("/api/v1/employees/%d", i)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
			wantResponse(t, w, 200, fmt.Sprint(i))
			if w.Header().Get("Content-Type") != "text/csv; charset=utf-8" {
				t.Error(w.Header())
			}
		})
	}
	wg.Wait()
	for _, tc := range []struct {
		method, path string
		status       int
	}{{"DELETE", "/api/v1/employees/7", 204}, {"HEAD", "/api/v1/employees/7", 200}, {"PUT", "/api/v1/employees/7", 405}, {"OPTIONS", "/api/v1/employees/7", 405}, {"POST", "/api/v1/employees/search", 200}} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.status {
			t.Fatal(tc, w.Code)
		}
		if tc.method == "HEAD" && w.Body.Len() != 0 {
			t.Fatal("HEAD body")
		}
	}
}

func TestBindingsRejectInconsistentSetup(t *testing.T) {
	for _, scenario := range []string{"missing routes", "native names only", "bound but native handler", "wrong action route", "foreign group", "missing route on bound action"} {
		t.Run(scenario, func(t *testing.T) {
			r := newRouter(t)
			d := bindingDescriptor(t)
			v1 := scopedGroup(t, r)
			b, err := controller.NewBindings(r, d)
			must(t, err)
			list, err := b.Bind("employees", "list", noContent)
			must(t, err)
			switch scenario {
			case "native names only", "bound but native handler":
				must(t, v1.GET("/employees", controller.Action(noContent), router.RouteOptions{Name: "employees.list"}))
				must(t, v1.POST("/search", controller.Action(noContent), router.RouteOptions{Name: "employees.search"}))
				must(t, v1.DELETE("/employees", controller.Action(noContent), router.RouteOptions{Name: "employees.delete"}))
				if scenario == "native names only" {
					b, err = controller.NewBindings(r, d)
					must(t, err)
				}
			case "wrong action route":
				// Actual list binding accidentally placed under the delete route name.
				err = list.Handle(v1, "DELETE", "/employees", router.RouteOptions{Name: "employees.delete"})
				if !errors.Is(err, controller.ErrConfiguration) {
					t.Fatal("mismatch accepted", err)
				}
			case "foreign group":
				other := newRouter(t)
				foreign := scopedGroup(t, other)
				err = list.Handle(foreign, "GET", "/employees", router.RouteOptions{Name: "employees.list"})
				if !errors.Is(err, controller.ErrConfiguration) {
					t.Fatal("foreign Router accepted", err)
				}
			case "missing route on bound action":
				must(t, list.Handle(v1, "GET", "/employees", router.RouteOptions{Name: "employees.list"}))
			}
			h, err := b.Finalize()
			if err == nil || h != nil {
				t.Fatal("inconsistent metadata published")
			}
			if scenario == "missing routes" || scenario == "missing route on bound action" {
				if !errors.Is(err, router.ErrNotFound) {
					t.Fatal(err)
				}
			} else if !errors.Is(err, controller.ErrConfiguration) {
				t.Fatal(err)
			}
			if scenario == "wrong action route" || scenario == "foreign group" {
				if _, nextErr := b.Bind("employees", "delete", noContent); nextErr != err {
					t.Fatal("post-registration failure was forgotten", nextErr, err)
				}
				if nextErr := list.Handle(v1, "GET", "/retry", router.RouteOptions{Name: "employees.search"}); nextErr != err {
					t.Fatal(nextErr)
				}
			}
		})
	}
}

func TestBindingConstructionErrors(t *testing.T) {
	r := newRouter(t)
	d := bindingDescriptor(t)
	for _, ds := range [][]*controller.Descriptor{nil, {nil}, {&controller.Descriptor{}}, {d, d}} {
		if _, err := controller.NewBindings(r, ds...); !errors.Is(err, controller.ErrConfiguration) {
			t.Fatal(err)
		}
	}
	if _, err := controller.NewBindings(nil, d); !errors.Is(err, controller.ErrConfiguration) {
		t.Fatal(err)
	}
	var nilAdapter *controller.Adapter
	if _, err := nilAdapter.NewBindings(r, d); !errors.Is(err, controller.ErrConfiguration) {
		t.Fatal(err)
	}
	conflict := d.Metadata()
	conflict.ID = "another"
	other, err := controller.NewDescriptor(conflict)
	must(t, err)
	if _, err = controller.NewBindings(r, d, other); !errors.Is(err, controller.ErrConfiguration) {
		t.Fatal("route name conflict accepted", err)
	}
	for _, empty := range []*controller.Bindings{nil, {}} {
		if _, err := empty.Finalize(); !errors.Is(err, controller.ErrConfiguration) {
			t.Fatal(err)
		}
		if _, err := empty.Bind("employees", "list", noContent); !errors.Is(err, controller.ErrConfiguration) {
			t.Fatal(err)
		}
	}
	for _, empty := range []*controller.BoundAction{nil, {}} {
		if err := empty.Handle(nil, "GET", "/", router.RouteOptions{Name: "list"}); !errors.Is(err, controller.ErrConfiguration) {
			t.Fatal(err)
		}
	}
	b, err := controller.NewBindings(r, d)
	must(t, err)
	for _, ids := range [][2]string{{"unknown", "list"}, {"employees", "unknown"}} {
		if _, err := b.Bind(ids[0], ids[1], noContent); !errors.Is(err, controller.ErrConfiguration) {
			t.Fatal(err)
		}
	}
	sentinel := errors.New("bad binding option")
	if _, err = b.Bind("employees", "list", nil); !errors.Is(err, controller.ErrConfiguration) {
		t.Fatal(err)
	}
	if _, err = b.Bind("employees", "list", noContent, func(*controller.Options) error { return sentinel }); err != sentinel {
		t.Fatal(err)
	}
	if _, err = b.Bind("employees", "list", noContent, controller.WithMetadata(d, "delete")); !errors.Is(err, controller.ErrConfiguration) {
		t.Fatal(err)
	}
	app, err := controller.New(controller.Options{Descriptor: d, ActionID: "delete"})
	must(t, err)
	incompatible, err := app.NewBindings(r, d)
	must(t, err)
	if _, err = incompatible.Bind("employees", "list", noContent); !errors.Is(err, controller.ErrConfiguration) {
		t.Fatal(err)
	}
	list, err := b.Bind("employees", "list", noContent)
	must(t, err)
	if err = list.Handle(nil, "GET", "/"); !errors.Is(err, controller.ErrConfiguration) {
		t.Fatal(err)
	}
	if err = list.Handle(nil, "GET", "/", router.RouteOptions{}, router.RouteOptions{}); !errors.Is(err, controller.ErrConfiguration) {
		t.Fatal(err)
	}
	if err = list.Handle(nil, "GET", "/", router.RouteOptions{}); !errors.Is(err, controller.ErrConfiguration) {
		t.Fatal(err)
	}
	// Native registration errors preserve their exact contracts and can be corrected.
	if err = list.Handle(nil, "TRACE", "/", router.RouteOptions{Name: "api.v1.employees.list"}); !errors.Is(err, router.ErrInvalidRoute) {
		t.Fatal(err)
	}
	must(t, list.Handle(nil, "GET", "/", router.RouteOptions{Name: "api.v1.employees.list"}))
	if err = list.Handle(nil, "GET", "/", router.RouteOptions{Name: "api.v1.employees.list"}); !errors.Is(err, router.ErrConflict) {
		t.Fatal(err)
	}
}

func TestBindingFinalizationRetryAndFreeze(t *testing.T) {
	m := controller.Metadata{ID: "employees", Title: "Employees", SourceLanguage: "en", Actions: []controller.ActionMetadata{{ID: "list", Label: "List", RouteNames: []string{"employees.list"}}}}
	d, err := controller.NewDescriptor(m)
	must(t, err)
	r := newRouter(t)
	b, err := controller.NewBindings(r, d)
	must(t, err)
	list, err := b.Bind("employees", "list", noContent)
	must(t, err)
	must(t, list.Handle(nil, "GET", "/", router.RouteOptions{Name: "employees.list", Access: router.Secure}))
	if h, err := b.Finalize(); h != nil || !errors.Is(err, router.ErrSecurity) {
		t.Fatal(err)
	}
	must(t, r.SetGuard(router.GuardFunc(func(*http.Request, router.Route) (router.Identity, error) {
		return router.Identity{Subject: "trusted"}, nil
	})))
	// Native middleware construction blocks compilation; no configuration may change meanwhile.
	entered, release := make(chan struct{}), make(chan struct{})
	must(t, r.Use(func(next http.Handler) http.Handler { close(entered); <-release; return next }))
	finished := make(chan error, 1)
	go func() { _, err := b.Finalize(); finished <- err }()
	<-entered
	if _, err = b.Finalize(); !errors.Is(err, controller.ErrFinalized) {
		t.Fatal(err)
	}
	if _, err = b.Bind("employees", "list", noContent); !errors.Is(err, controller.ErrFinalized) {
		t.Fatal(err)
	}
	if err = list.Handle(nil, "POST", "/", router.RouteOptions{Name: "another"}); !errors.Is(err, controller.ErrFinalized) {
		t.Fatal(err)
	}
	close(release)
	must(t, <-finished)
	h, err := b.Finalize()
	must(t, err)
	wantResponse(t, request(h, "GET", ""), 204, "")
	// Descriptive-only Locale actions are still valid descriptors, but executable
	// bindings explicitly require routes. This doesn't change synchronization.
	m.Actions[0].RouteNames = nil
	unrouted, err := controller.NewDescriptor(m)
	must(t, err)
	empty, err := controller.NewBindings(newRouter(t), unrouted)
	must(t, err)
	if _, err = empty.Finalize(); !errors.Is(err, controller.ErrConfiguration) {
		t.Fatal(err)
	}
}

func TestBindingManifestLimitsAndIndependentControllers(t *testing.T) {
	var descriptors []*controller.Descriptor
	for i := range 39 {
		m := controller.Metadata{ID: fmt.Sprintf("controller%d", i), Title: "Title", SourceLanguage: "en"}
		for j := range 256 {
			m.Actions = append(m.Actions, controller.ActionMetadata{ID: fmt.Sprintf("action%d", j), Label: "Action"})
		}
		d, err := controller.NewDescriptor(m)
		must(t, err)
		descriptors = append(descriptors, d)
	}
	if _, err := controller.NewBindings(newRouter(t), descriptors...); !errors.Is(err, locale.ErrLimit) {
		t.Fatal(err)
	}
	r := newRouter(t)
	var ds []*controller.Descriptor
	for _, id := range []string{"employees", "teams"} {
		d, err := controller.NewDescriptor(controller.Metadata{ID: id, Title: id, SourceLanguage: "en", Actions: []controller.ActionMetadata{{ID: "list", Label: "List", RouteNames: []string{id + ".list"}}}})
		must(t, err)
		ds = append(ds, d)
	}
	b, err := controller.NewBindings(r, ds...)
	must(t, err)
	for _, id := range []string{"employees", "teams"} {
		bound, err := b.Bind(id, "list", noContent)
		must(t, err)
		must(t, bound.Handle(nil, "GET", "/"+id, router.RouteOptions{Name: id + ".list"}))
	}
	h, err := b.Finalize()
	must(t, err)
	for _, path := range []string{"/employees", "/teams"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		wantResponse(t, w, 204, "")
	}
}

func TestBindingCompilationPanicDoesNotFreezeSetup(t *testing.T) {
	r := newRouter(t)
	d, err := controller.NewDescriptor(controller.Metadata{ID: "employees", Title: "Employees", SourceLanguage: "en", Actions: []controller.ActionMetadata{{ID: "list", Label: "List", RouteNames: []string{"employees.list"}}}})
	must(t, err)
	b, err := controller.NewBindings(r, d)
	must(t, err)
	list, err := b.Bind("employees", "list", noContent)
	must(t, err)
	must(t, list.Handle(nil, "GET", "/", router.RouteOptions{Name: "employees.list"}))
	sentinel := errors.New("application middleware compilation panic")
	attempts := 0
	must(t, r.Use(func(next http.Handler) http.Handler {
		attempts++
		if attempts == 1 {
			panic(sentinel)
		}
		return next
	}))
	expectConstructionPanic(t, func() { _, _ = b.Finalize() }, sentinel)
	h, err := b.Finalize()
	must(t, err)
	wantResponse(t, request(h, "GET", ""), 204, "")
	if attempts != 2 {
		t.Fatal("native compilation was not retried", attempts)
	}
}

func TestBindingOptionsCanUseSetupAPIs(t *testing.T) {
	for _, finalize := range []bool{false, true} {
		r := newRouter(t)
		d, err := controller.NewDescriptor(controller.Metadata{ID: "employees", Title: "Employees", SourceLanguage: "en", Actions: []controller.ActionMetadata{{ID: "list", Label: "List", RouteNames: []string{"employees.list"}}}})
		must(t, err)
		b, err := controller.NewBindings(r, d)
		must(t, err)
		// An application option can reenter setup. The outer construction must not
		// deadlock, replace the nested binding or publish after finalization.
		_, err = b.Bind("employees", "list", noContent, func(*controller.Options) error {
			inner, err := b.Bind("employees", "list", noContent)
			if err != nil {
				return err
			}
			if !finalize {
				return nil
			}
			if err = inner.Handle(nil, "GET", "/", router.RouteOptions{Name: "employees.list"}); err != nil {
				return err
			}
			_, err = b.Finalize()
			return err
		})
		if finalize {
			if !errors.Is(err, controller.ErrFinalized) {
				t.Fatal(err)
			}
		} else if !errors.Is(err, controller.ErrConfiguration) {
			t.Fatal(err)
		}
	}
}

func TestFinalizedBindingInspection(t *testing.T) {
	var empty *controller.BoundAction
	if _, err := empty.Binding("employees.list"); !errors.Is(err, controller.ErrConfiguration) {
		t.Fatal(err)
	}
	r := newRouter(t)
	d, err := controller.NewDescriptor(controller.Metadata{ID: "employees", Title: "Employees", SourceLanguage: "en", Actions: []controller.ActionMetadata{{ID: "list", Label: "List", RouteNames: []string{"employees.list"}}}})
	must(t, err)
	bindings, err := controller.NewBindings(r, d)
	must(t, err)
	action, err := bindings.Bind("employees", "list", noContent)
	must(t, err)
	if _, err = action.Binding("employees.list"); !errors.Is(err, controller.ErrConfiguration) {
		t.Fatal(err)
	}
	must(t, action.Handle(nil, "GET", "/employees", router.RouteOptions{Name: "employees.list", Tags: []string{"original"}}))
	_, err = bindings.Finalize()
	must(t, err)
	route, err := action.Binding("employees.list")
	must(t, err)
	route.Tags[0] = "modified"
	again, err := action.Binding("employees.list")
	must(t, err)
	if again.Tags[0] != "original" {
		t.Fatal("mutable finalized binding")
	}
	if _, err = action.Binding("missing"); !errors.Is(err, controller.ErrConfiguration) {
		t.Fatal(err)
	}
}

func TestBoundIdentityIsExplicitAndFinalized(t *testing.T) {
	var nilBinding *controller.BoundAction
	if _, e := nilBinding.Identity(); !errors.Is(e, controller.ErrConfiguration) {
		t.Fatal(e)
	}
	r := newRouter(t)
	d, e := controller.NewDescriptor(controller.Metadata{ID: "employees", Title: "Employees", SourceLanguage: "en", Actions: []controller.ActionMetadata{{ID: "edit", Label: "Edit", RouteNames: []string{"employees.edit"}}}})
	must(t, e)
	b, e := controller.NewBindings(r, d)
	must(t, e)
	a, e := b.Bind("employees", "edit", noContent)
	must(t, e)
	if _, e = a.Identity(); !errors.Is(e, controller.ErrConfiguration) {
		t.Fatal(e)
	}
	must(t, a.Handle(nil, "POST", "/employees/{id}", router.RouteOptions{Name: "employees.edit"}))
	_, e = b.Finalize()
	must(t, e)
	id, e := a.Identity()
	must(t, e)
	if id.ControllerID != "employees" || id.ActionID != "edit" {
		t.Fatal(id)
	}
	id.ActionID = "delete"
	again, e := a.Identity()
	must(t, e)
	if again.ActionID != "edit" {
		t.Fatal("mutable identity")
	}
}
