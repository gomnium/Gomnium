package grid

import "testing"

func TestViewSchemaSeparatesTableAndDetails(t *testing.T) {
	c := config()
	c.Fields = []FieldOptions{{ID: "salary", Views: &Views{Detail: true}}}
	g := newGrid(t, c, base())
	for _, view := range []View{Table, Detail, Create, Update, Export} {
		s, err := g.SchemaForView(ctx, actor, view)
		if err != nil {
			t.Fatal(err)
		}
		salary := false
		for _, f := range s.Fields {
			if f.ID == "internal" {
				t.Fatal("internal field exposed")
			}
			if f.ID == "salary" {
				salary = true
			}
		}
		if salary != (view == Detail) {
			t.Fatalf("salary included in %s: %v", view, salary)
		}
	}
}
