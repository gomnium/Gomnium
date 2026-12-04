package application

import (
	"net/http"
	"testing"

	"github.com/gomnium/gomnium/router"
	"github.com/gomnium/gomnium/router/stdlib"
)

func TestRouteProviderUsesMountingApplicationID(t *testing.T) {
	rt, err := router.New(stdlib.Name, stdlib.Options{})
	if err != nil {
		t.Fatal(err)
	}
	add := func(path string) error {
		return rt.Handle("GET", path, http.NotFoundHandler(), router.RouteOptions{Access: router.Public})
	}
	plugin := func(id, path string) Plugin {
		return Plugin{Entry: Entry{ID: id, API: 1}, Mount: func() (func() error, error) {
			return func() error { return add(path + "/later") }, add(path)
		}}
	}
	apps, err := New([]string{"administration", "directory"}, plugin("administration", "/api/settings/overview"), plugin("directory", "/api/employees"))
	if err != nil {
		t.Fatal(err)
	}
	if err = apps.MountWithRouter(rt); err != nil {
		t.Fatal(err)
	}
	if err = add("/host"); err != nil {
		t.Fatal(err)
	}
	want := []string{"administration", "directory", "administration", "directory", ""}
	routes := rt.Routes()
	if len(routes) != len(want) {
		t.Fatal(routes)
	}
	for i, route := range routes {
		if route.Provider != want[i] {
			t.Errorf("%s provider = %q, want %q", route.Pattern, route.Provider, want[i])
		}
	}
}
