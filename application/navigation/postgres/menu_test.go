package postgres

import (
	"testing"

	"github.com/gomnium/gomnium/application"
)

func TestMenuPreservesCrossAppGroupsAndSkipsRevokedAndRemovedTargets(t *testing.T) {
	pages := map[string][]application.Page{"library": {{ID: "books"}}, "empty": {}}
	settings := map[string]DrawerSettings{"_drawer-1": {Title: "Work"}, "removed": {Title: "Removed"}}
	entries := []Entry{
		{Kind: "link", Owner: "_drawer-1", Target: "library/private"},
		{Kind: "group", Owner: "_drawer-1", Target: "library/private"},
		{Kind: "link", Owner: "_drawer-1", Target: "library/books"},
		{Kind: "link", Owner: "empty", Target: "library/books"},
		{Kind: "link", Owner: "removed", Target: "library/books"},
	}
	got := projectMenu(pages, entries, settings)
	if len(got) != 3 || got[0].Target != "" || got[0].Drawer == nil || got[0].Drawer.Title != "Work" || got[1].Drawer != nil || got[1].Target != "library/books" || got[2].Owner != "empty" {
		t.Fatal(got)
	}
	if entries[1].Target == "" || len(settings) != 2 {
		t.Fatal("mutated stored navigation")
	}
}
