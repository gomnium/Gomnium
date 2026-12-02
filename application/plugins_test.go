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
