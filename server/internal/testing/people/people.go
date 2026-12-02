// Package people is an executed application-registration fixture.
package people

import (
	"github.com/gomnium/gomnium/controller"
	"github.com/gomnium/gomnium/router"
)

func Descriptor() (*controller.Descriptor, error) {
	return controller.NewDescriptor(controller.Metadata{ID: "people", Title: "People", SourceLanguage: "en", Actions: []controller.ActionMetadata{{ID: "list", Label: "List", RouteNames: []string{"people.list"}}}})
}

func Register(bindings *controller.Bindings, group *router.Group) error {
	a, err := bindings.Bind("people", "list", func(c *controller.Context) error { return c.Text(200, "people") })
	if err != nil {
		return err
	}
	return a.Handle(group, "GET", "/people", router.RouteOptions{Name: "people.list"})
}
