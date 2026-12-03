package locale

import (
	"errors"
	"testing"
)

func TestEditorSyncPublishAndStaleWrite(t *testing.T) {
	ctx := t.Context()
	editor := Editor{Store: &memory{state: EmptyState()}}
	src := EmptyState()
	src.Languages["en"] = Language{Tag: "en", Name: "English", Enabled: true, Default: true}
	d := descriptor("ui.save")
	src.Messages[d.Key] = Message{Descriptor: d, Revision: d.Revision()}
	if err := editor.Sync(ctx, src); err != nil {
		t.Fatal(err)
	}
	if err := editor.Add(ctx, "de-AT", "Deutsch (Österreich)"); err != nil {
		t.Fatal(err)
	}
	view, err := editor.View(ctx, "de-AT")
	if err != nil || len(view.Entries) != 1 || !view.Entries[0].Missing {
		t.Fatalf("missing view: %+v %v", view, err)
	}
	forms := Forms{Other: "Speichere {{.Name}}"}
	if err = editor.Save(ctx, "operator", view.Version, "de-AT", d.Key, forms); err != nil {
		t.Fatal(err)
	}
	if err = editor.Save(ctx, "operator", view.Version, "de-AT", d.Key, forms); !errors.Is(err, ErrStale) {
		t.Fatalf("stale edit: %v", err)
	}
	if err = editor.Sync(ctx, src); err != nil {
		t.Fatal(err)
	}
	state, _ := editor.Store.Load(ctx)
	snapshot, err := NewSnapshot(state)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := snapshot.Export("de-AT")
	if err != nil || cat.Messages[d.Key] != forms {
		t.Fatalf("publication: %v %v", cat.Messages, err)
	}
}
