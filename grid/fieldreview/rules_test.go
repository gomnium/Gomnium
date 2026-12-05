package fieldreview

import (
	"github.com/gomnium/gomnium/grid"
	"testing"
)

func TestReviewAndUnion(t *testing.T) {
	f := grid.ReviewField{ID: "salary", Revision: "v2", View: true, Update: true}
	manager := Rules{Defaults: Decisions{"allow", "allow", "deny"}, Fields: map[string]Field{"salary": {Revision: "v2", Decisions: Decisions{"inherit", "allow", "deny"}}}}
	payroll := Rules{Defaults: Decisions{"deny", "deny", "allow"}, Fields: map[string]Field{"salary": {Revision: "v2", Decisions: Decisions{"deny", "inherit", "inherit"}}}}
	if !manager.Valid([]grid.ReviewField{f}) {
		t.Fatal("valid review rejected")
	}
	for _, roles := range [][]Rules{{manager, payroll}, {payroll, manager}} {
		if got := Effective(f, [][]Rules{{roles[0]}, {roles[1]}}); got != (Access{View: true, Update: true}) {
			t.Fatal(got)
		}
	}
	if got := Effective(f, [][]Rules{{manager, payroll}}); got.View || got.Update {
		t.Fatal("child inherit or deny ignored", got)
	}
	child := Rules{Defaults: manager.Defaults, Fields: map[string]Field{"salary": {Revision: "v2", Decisions: Decisions{"allow", "inherit", "deny"}}}}
	if got := Effective(f, [][]Rules{{child, payroll}}); !got.View || got.Update {
		t.Fatal("explicit child overrides ignored", got)
	}
	if got := Effective(f, [][]Rules{{child, payroll}, {payroll}}); !got.View || !got.Update {
		t.Fatal("independent assignment did not grant access", got)
	}
	f.Revision = "v3"
	if manager.Valid([]grid.ReviewField{f}) || Effective(f, [][]Rules{{manager, payroll}}) != (Access{}) {
		t.Fatal("changed field inherited prior approval")
	}
	if Effective(f, [][]Rules{{{Defaults: manager.Defaults}}}) != (Access{}) {
		t.Fatal("new field inherited before review")
	}
}

func TestRequiredByRoleAndWriteOperation(t *testing.T) {
	f := grid.ReviewField{ID: "department", Revision: "r1", ConfigurableRequired: true, Create: true, Update: true}
	fields := []grid.ReviewField{f}
	rules := Rules{Defaults: Decisions{"allow", "allow", "allow"}, Fields: map[string]Field{"department": {
		Revision: "r1", Decisions: Decisions{"inherit", "inherit", "inherit"}, Required: grid.Requirement{Create: true},
	}}}
	if !rules.Valid(fields) {
		t.Fatal("valid create requirement rejected")
	}
	merged := map[string]grid.Requirement{}
	rules.AddRequirements(merged, fields)
	if err := grid.ValidateRequired(merged, grid.CreatePermission, nil); err == nil {
		t.Fatal("missing department on create")
	}
	if err := grid.ValidateRequired(merged, grid.UpdatePermission, nil); err != nil {
		t.Fatal(err)
	}
	row := rules.Fields["department"]
	row.Required = grid.Requirement{Update: true}
	rules.Fields["department"] = row
	rules.AddRequirements(merged, fields)
	for _, value := range []any{nil, "   ", []int{}} {
		if err := grid.ValidateRequired(merged, grid.UpdatePermission, map[string]any{"department": value}); err == nil {
			t.Fatalf("accepted empty %v", value)
		}
	}
	for _, value := range []any{7, false, 0, []int{2}} {
		if err := grid.ValidateRequired(merged, grid.UpdatePermission, map[string]any{"department": value}); err != nil {
			t.Fatal(err)
		}
	}
	fields[0].Revision = "r2"
	fresh := map[string]grid.Requirement{}
	rules.AddRequirements(fresh, fields)
	if len(fresh) != 0 {
		t.Fatal("obsolete revision applied")
	}
}
