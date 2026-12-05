package application

import (
	"errors"
	"slices"
	"testing"
)

func TestSelectionAndMountOrder(t *testing.T) {
	var steps []string
	module := func(id string, permissions ...string) Plugin {
		return Plugin{Entry: Entry{id, 1}, AnyPermission: permissions, Mount: func() (func() error, error) {
			steps = append(steps, "mount "+id)
			return func() error { steps = append(steps, "finish "+id); return nil }, nil
		}}
	}
	installed := []Plugin{module("directory", "employees:read", "departments:read"), module("settings", "settings:read"), module("mail")}
	r, err := New([]string{"mail", "directory"}, installed...)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Mount(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(steps, []string{"mount mail", "mount directory", "finish mail", "finish directory"}) {
		t.Fatal(steps)
	}
	if !slices.Equal(r.Visible([]string{"departments:read"}), []Entry{{"mail", 1}, {"directory", 1}}) || !slices.Equal(r.Visible(nil), []Entry{{"mail", 1}}) {
		t.Fatal("incorrect visibility")
	}
	if !slices.Equal(r.Permissions(), []string{"departments:read", "employees:read"}) {
		t.Fatal(r.Permissions())
	}
	empty, err := New(nil, installed...)
	if err != nil || len(empty.Visible(nil)) != 0 {
		t.Fatal("empty host", err)
	}
	for _, ids := range [][]string{{"unknown"}, {"mail", "mail"}} {
		if _, err := New(ids, installed...); err == nil {
			t.Fatal(ids)
		}
	}
	if _, err := New(nil, installed[0], installed[0]); err == nil {
		t.Fatal("duplicate install")
	}
	if _, err := New(nil, Plugin{}); err == nil {
		t.Fatal("invalid install")
	}
}
func TestMountErrorsAbortStartup(t *testing.T) {
	failed := errors.New("setup failed")
	for _, mount := range []func() (func() error, error){
		func() (func() error, error) { return nil, failed },
		func() (func() error, error) { return func() error { return failed }, nil },
	} {
		r, err := New([]string{"demo"}, Plugin{Entry: Entry{"demo", 1}, Mount: mount})
		if err != nil {
			t.Fatal(err)
		}
		if !errors.Is(r.Mount(), failed) {
			t.Fatal("setup failure lost")
		}
	}
}

func TestFrontendOnlyPagesUseRegisteredGrant(t *testing.T) {
	p := Plugin{Entry: Entry{"tools", 1}, Pages: []Page{{ID: "calculator", Title: "Calculator", Permission: "tools:calculator"}}, Permissions: map[string]string{"tools:calculator": "Open the calculator."}, Mount: func() (func() error, error) { return nil, nil }}
	r, err := New([]string{"tools"}, p)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.VisiblePages(nil)["tools"]) != 0 {
		t.Fatal("ungranted page visible")
	}
	pages := r.VisiblePages([]string{"tools:calculator"})
	if len(pages["tools"]) != 1 || pages["tools"][0].Grid != "" {
		t.Fatal(pages)
	}
	pages["tools"][0].ID = "mutated"
	if r.Pages()["tools"][0].ID != "calculator" {
		t.Fatal("session mutated installed catalog")
	}
	definitions, err := r.PermissionDefinitions()
	if err != nil || definitions["tools:calculator"] != "Open the calculator." {
		t.Fatal(definitions, err)
	}
}

func TestPageGrantDoesNotRequireActionPermissions(t *testing.T) {
	p := Plugin{Entry: Entry{"administration", 1}, AnyPermission: []string{"policy:manage"},
		Pages: []Page{{ID: "administration.navigation", Title: "Navigation", InitialPermission: "policy:manage"}},
		Mount: func() (func() error, error) { return nil, nil }}
	r, err := New([]string{p.ID}, p)
	if err != nil {
		t.Fatal(err)
	}
	grant := PageGrant(p.ID, p.Pages[0].ID)
	if len(r.Visible([]string{grant})) != 1 || len(r.VisiblePages([]string{grant})[p.ID]) != 1 {
		t.Fatal("route grant alone must open the page")
	}
	for _, key := range []string{"policy:manage", "navigation:manage-drawers", "navigation:edit-points"} {
		if len(r.VisiblePages([]string{key})[p.ID]) != 0 {
			t.Fatal("unexpected page access from", key)
		}
	}
}
