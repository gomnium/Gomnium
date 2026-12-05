package systemtext_test

import (
	"errors"
	"testing"
	"testing/fstest"

	"github.com/gomnium/gomnium/locale"
	"github.com/gomnium/gomnium/locale/systemtext"
)

func TestApplicationCanOverrideSourcesAndIndividualLanguages(t *testing.T) {
	f := fstest.MapFS{
		"publication.json": {Data: []byte(`{"default":"en","revision":3}`)},
		"en.json":          {Data: []byte(`{"name":"English","messages":{"ui.close":"Exit"}}`)},
		"de.json":          {Data: []byte(`{"name":"Deutsch","messages":{"ui.save":"Sichern"}}`)},
	}
	opts := locale.DictionaryOptions{Owner: "store", Bundles: []func(*locale.State) error{systemtext.Import}}
	s, err := locale.ReadDictionaries(f, opts)
	if err != nil {
		t.Fatal(err)
	}
	action := s.Messages["actions.edit"]
	if s.Version != 3 || action.Owner != "common" || action.Origin != locale.System || s.Messages["ui.save"].Owner != "gomnium" {
		t.Fatal("missing shared defaults")
	}
	if s.Messages["ui.close"].Source.Other != "Exit" || s.Messages["ui.close"].Owner != "store" || s.Messages["ui.close"].External {
		t.Fatal("lost host override")
	}
	if s.Translations[locale.Pair{Key: "ui.save", Language: "de"}].Published.Other != "Sichern" {
		t.Fatal("lost German override")
	}
	if _, ok := s.Translations[locale.Pair{Key: "ui.close", Language: "de"}]; ok {
		t.Fatal("default German copy mislabeled as translation of new source")
	}
	if err := systemtext.Import(&s); err != nil {
		t.Fatal(err)
	}
	f["de.json"].Data = []byte(`{"name":"Deutsch","messages":{"typo.missing":"unbekannt"}}`)
	if _, err := locale.ReadDictionaries(f, opts); !errors.Is(err, locale.ErrInvalid) {
		t.Fatal(err)
	}
	delete(f, "de.json")
	s, err = locale.ReadDictionaries(f, opts)
	if err != nil || len(s.Languages) != 1 {
		t.Fatal("unexpected language", err)
	}
}
