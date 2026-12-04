package locale

import (
	"context"
	"fmt"
	"testing"
)

func TestFillLanguageResumeAndPreserveEdits(t *testing.T) {
	s, store, p, _ := setup(t)
	editor := Editor{Store: store}
	var descriptors []Descriptor
	for i := 0; i < 16; i++ {
		descriptors = append(descriptors, descriptor(fmt.Sprintf("app.entry%02d", i)))
	}
	descriptors[15].External = false
	_, err := s.Sync(t.Context(), p, metadata(t, descriptors...))
	must(t, err)
	human := Forms{Other: "Manual {{.Name}}"}
	save := func(key string) {
		state, e := store.Load(t.Context())
		must(t, e)
		must(t, editor.Save(t.Context(), "user", state.Version, "de", key, human))
	}
	save(descriptors[0].Key)
	calls := 0
	provider := machineFunc(func(_ context.Context, b Batch) ([]MachineResult, error) {
		calls++
		if calls == 1 {
			save(descriptors[1].Key)
		}
		var results []MachineResult
		for _, m := range b.Messages {
			if m.Key == descriptors[15].Key || m.Key == descriptors[0].Key {
				t.Fatal("ineligible message sent")
			}
			results = append(results, MachineResult{m.Key, Forms{Other: "Translated {{.Name}}"}})
		}
		return results, nil
	})
	first, err := editor.FillMissing(t.Context(), provider, "operator", "de", "")
	must(t, err)
	if first.Saved != 11 || first.Next == "" {
		t.Fatal(first)
	}
	second, err := editor.FillMissing(t.Context(), provider, "operator", "de", "")
	must(t, err)
	if second.Saved != 2 || second.Next != "" {
		t.Fatal(second)
	}
	again, err := editor.FillMissing(t.Context(), provider, "operator", "de", "")
	must(t, err)
	if again.Saved != 0 || calls != 2 {
		t.Fatal(again, calls)
	}
	state, _ := store.Load(t.Context())
	if state.Translations[Pair{descriptors[1].Key, "de"}].Published != human {
		t.Fatal("overwrote concurrent edit")
	}
}
