// Package reports is an independent application-registration fixture.
package reports

import (
	"github.com/gomnium/gomnium/controller"
	"github.com/gomnium/gomnium/router"
)

func Descriptor() (*controller.Descriptor, error) {
	return controller.NewDescriptor(controller.Metadata{ID: "reports", Title: "Reports", SourceLanguage: "en", Actions: []controller.ActionMetadata{{ID: "list", Label: "List", RouteNames: []string{"reports.list"}}}})
}

func Register(bindings *controller.Bindings, group *router.Group) error {
	a, err := bindings.Bind("reports", "list", func(c *controller.Context) error { return c.Text(200, "reports") })
	if err != nil {
		return err
	}
	return a.Handle(group, "GET", "/reports", router.RouteOptions{Name: "reports.list"})
}
