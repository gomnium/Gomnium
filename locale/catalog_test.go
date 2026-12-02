package locale

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestControllerDescriptorsRegionalCatalogsAndCLDR(t *testing.T) {
	state := EmptyState()
	state.Version = 42
	for _, l := range []Language{{Tag: "en", Name: "English", Enabled: true, Default: true}, {Tag: "de-DE", Name: "German", Enabled: true, Fallback: "en"}, {Tag: "de-AT", Name: "Austrian German", Enabled: true, Fallback: "de-DE"}, {Tag: "ru", Name: "Russian", Enabled: true, Fallback: "en"}, {Tag: "fr", Name: "French", Enabled: false}} {
		state.Languages[l.Tag] = l
	}
	d := Descriptor{Key: "controllers.employees.subtitle", SourceLanguage: "en", Source: Forms{One: "One employee", Other: "{{.Count}} employees"}, Origin: Controller, Owner: "employees", Public: true}
	m := metadata(t, d)
	state.Messages[d.Key] = Message{Descriptor: m.Descriptors()[0], Revision: d.Revision()}
	ru := Forms{One: "{{.Count}} сотрудник", Few: "{{.Count}} сотрудника", Many: "{{.Count}} сотрудников", Other: "{{.Count}} сотрудника"}
	state.Translations[Pair{d.Key, "ru"}] = Translation{Key: d.Key, Language: "ru", Content: ru, Status: Published, Revision: d.Revision(), Published: ru, PublishedRevision: d.Revision()}
	de := Forms{One: "Eine Person", Other: "{{.Count}} Personen"}
	state.Translations[Pair{d.Key, "de-DE"}] = Translation{Key: d.Key, Language: "de-DE", Content: de, Status: Published, Revision: d.Revision(), Published: de, PublishedRevision: d.Revision()}
	snapshot, e := NewSnapshot(state)
	must(t, e)
	for _, tc := range []struct {
		tag   string
		count any
		want  string
	}{{"ru", 1, "1 сотрудник"}, {"ru", 2, "2 сотрудника"}, {"ru", 5, "5 сотрудников"}, {"ru", "1.5", "1.5 сотрудника"}, {"de-AT", 1, "Eine Person"}, {"de-CH", uint(2), "2 Personen"}} {
		got, e := snapshot.Translate(tc.tag, d.Key, Data{"Count": tc.count}, tc.count)
		must(t, e)
		if got != tc.want {
			t.Fatal(got, tc.want)
		}
	}
	catalog, e := snapshot.Export("de-AT")
	must(t, e)
	if catalog.Language != "de-AT" || catalog.MessageLanguages[d.Key] != "de-DE" || len(catalog.Languages) != 4 {
		t.Fatal(catalog)
	}
	// Obsolete definitions never become public, and disabled source languages do
	// not bypass the enabled-language boundary when there is no fallback content.
	old := d
	old.Key = "controllers.old.subtitle"
	state.Messages[old.Key] = Message{Descriptor: old, Revision: old.Revision(), Obsolete: true}
	french := d
	french.Key = "controllers.french.title"
	french.SourceLanguage = "fr"
	state.Messages[french.Key] = Message{Descriptor: french, Revision: french.Revision()}
	snapshot, e = NewSnapshot(state)
	must(t, e)
	_, e = snapshot.Translate("en", french.Key, nil, 1)
	want(t, e, ErrNotFound)
	catalog, e = snapshot.Export("en")
	must(t, e)
	if len(catalog.Messages) != 1 {
		t.Fatal(catalog)
	}
}
func TestStateIntegrityAndAggregateBounds(t *testing.T) {
	s, m, p, _ := setup(t)
	d := descriptor("common.save")
	syncOne(t, s, p, d)
	must(t, s.Edit(t.Context(), p, m.state.Version, d.Key, "de", d.Revision(), Forms{Other: "Speichern {{.Name}}"}))
	for _, change := range []func(*State){
		func(s *State) { l := s.Languages["en"]; l.Default = false; s.Languages["en"] = l },
		func(s *State) { l := s.Languages["de"]; l.Fallback = "missing"; s.Languages["de"] = l },
		func(s *State) { msg := s.Messages[d.Key]; msg.Revision = "broken"; s.Messages[d.Key] = msg },
		func(s *State) {
			msg := s.Messages[d.Key]
			msg.SourceLanguage = "fr"
			msg.Revision = msg.Descriptor.Revision()
			s.Messages[d.Key] = msg
		},
		func(s *State) {
			tr := s.Translations[Pair{d.Key, "de"}]
			tr.Key = "missing"
			s.Translations[Pair{d.Key, "de"}] = tr
		},
		func(s *State) {
			tr := s.Translations[Pair{d.Key, "de"}]
			tr.Status = "other"
			s.Translations[Pair{d.Key, "de"}] = tr
		},
		func(s *State) {
			tr := s.Translations[Pair{d.Key, "de"}]
			tr.Content = Forms{}
			s.Translations[Pair{d.Key, "de"}] = tr
		},
		func(s *State) {
			tr := s.Translations[Pair{d.Key, "de"}]
			tr.Content = Forms{Other: "{{.Leak}}"}
			s.Translations[Pair{d.Key, "de"}] = tr
		},
		func(s *State) {
			tr := s.Translations[Pair{d.Key, "de"}]
			tr.PublishedRevision = d.Revision()
			s.Translations[Pair{d.Key, "de"}] = tr
		},
		func(s *State) {
			tr := s.Translations[Pair{d.Key, "de"}]
			delete(s.Translations, Pair{d.Key, "de"})
			tr.Language = "fr"
			s.Translations[Pair{d.Key, "fr"}] = tr
		},
	} {
		copy := m.state.Clone()
		change(&copy)
		want(t, copy.Validate(), ErrInvalid)
	}
	over := EmptyState()
	for i := range MaxMessages + 1 {
		over.Messages[fmt.Sprint(i)] = Message{}
	}
	want(t, over.Validate(), ErrLimit)
	over = m.state.Clone()
	for i := range 2100 {
		msg := d
		msg.Key = fmt.Sprintf("common.key%d", i)
		msg.Source.Other = strings.Repeat("x", MaxText)
		over.Messages[msg.Key] = Message{Descriptor: msg, Revision: msg.Revision()}
	}
	want(t, over.Validate(), ErrLimit)
}

// This wire fixture protects the neutral contract independently of any client.
func TestCanonicalCatalogJSON(t *testing.T) {
	state := EmptyState()
	state.Version = 12
	state.Languages["en"] = Language{Tag: "en", Name: "English", Enabled: true, Default: true}
	state.Languages["de"] = Language{Tag: "de", Name: "Deutsch", Enabled: true, Fallback: "en"}
	for _, d := range []Descriptor{
		{Key: "employees.count", SourceLanguage: "en", Source: Forms{One: "One employee", Other: "{{.Count}} employees"}, Origin: Application, Owner: "employees", Public: true},
		{Key: "employees.secret", SourceLanguage: "en", Source: Forms{Other: "private"}, Origin: Application, Owner: "employees"},
	} {
		state.Messages[d.Key] = Message{Descriptor: d, Revision: d.Revision()}
	}
	snapshot, err := NewSnapshot(state)
	must(t, err)
	catalog, err := snapshot.Export("de-AT")
	must(t, err)
	data, err := json.Marshal(catalog)
	must(t, err)
	expected := `{"format":"gomnium.locale.v1","version":12,"language":"de","languages":[{"tag":"de","name":"Deutsch","enabled":true,"default":false,"fallback":"en"},{"tag":"en","name":"English","enabled":true,"default":true}],"messages":{"employees.count":{"one":"One employee","other":"{{.Count}} employees"}},"message_languages":{"employees.count":"en"}}`
	if string(data) != expected {
		t.Fatalf("catalog wire contract drift: %s", data)
	}
	// Every export is detached, and repeated serialization stays byte-identical.
	catalog.Messages["employees.count"] = Forms{Other: "mutated"}
	again, err := snapshot.Export("de")
	must(t, err)
	next, err := json.Marshal(again)
	must(t, err)
	if !bytes.Equal(data, next) {
		t.Fatal("catalog changed after client mutation")
	}
}
