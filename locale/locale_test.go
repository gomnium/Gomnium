package locale

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/rbac"
)

type memory struct {
	mu    sync.Mutex
	state State
	err   error
}

func (m *memory) Load(context.Context) (State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state.Clone(), m.err
}
func (m *memory) Update(ctx context.Context, fn func(*State) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return m.err
	}
	next := m.state.Clone()
	if e := fn(&next); e != nil {
		return e
	}
	if !reflect.DeepEqual(next, m.state) {
		next.Version++
		m.state = next
	}
	return nil
}

type account struct{ auth.UserStore }

func (account) Find(context.Context, auth.Key) (auth.User, error) {
	return auth.User{ID: "operator"}, nil
}

type policy struct {
	deny string
	err  error
}

func (p *policy) Check(_ context.Context, _ auth.Principal, _ rbac.Match, keys []string) (bool, error) {
	return keys[0] != p.deny, p.err
}
func principal(t *testing.T) auth.Principal {
	t.Helper()
	a, e := auth.NewService(auth.Options{Store: account{}})
	must(t, e)
	p, e := a.Resume(t.Context(), auth.SessionRecord{UserID: "operator", Key: auth.Key{Provider: "local", Issuer: "local", Subject: "operator"}, AuthenticatedAt: time.Now()})
	must(t, e)
	return p
}
func permissions() Permissions {
	return Permissions{"locale:read", "locale:languages", "locale:sync", "locale:edit", "locale:review", "locale:publish", "locale:machine"}
}
func setup(t *testing.T) (*Service, *memory, auth.Principal, *policy) {
	t.Helper()
	m := &memory{state: EmptyState()}
	p := &policy{}
	a, e := rbac.New(p)
	must(t, e)
	s, e := NewService(Options{m, a, permissions()})
	must(t, e)
	actor := principal(t)
	must(t, s.SetLanguage(t.Context(), actor, Language{Tag: "en", Name: "English", Enabled: true, Default: true}))
	must(t, s.SetLanguage(t.Context(), actor, Language{Tag: "de", Name: "Deutsch", Enabled: true, Fallback: "en"}))
	return s, m, actor, p
}
func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func want(t *testing.T, e, target error) {
	t.Helper()
	if !errors.Is(e, target) {
		t.Fatalf("got %v want %v", e, target)
	}
}
func descriptor(key string) Descriptor {
	return Descriptor{Key: key, SourceLanguage: "en", Source: Forms{Other: "Save {{.Name}}"}, Origin: Application, Owner: "common", Public: true, External: true}
}
func metadata(t *testing.T, ds ...Descriptor) *Metadata {
	t.Helper()
	m := &Metadata{}
	must(t, m.Register(ds...))
	return m
}
func syncOne(t *testing.T, s *Service, p auth.Principal, d Descriptor) {
	t.Helper()
	_, e := s.Sync(t.Context(), p, metadata(t, d))
	must(t, e)
}

func TestMetadataAtomicDiscoveryAndValidation(t *testing.T) {
	d := descriptor("common.save")
	m := metadata(t, d)
	want(t, m.Register(d), ErrConflict)
	want(t, m.Register(descriptor("common.cancel"), descriptor("common.cancel")), ErrConflict)
	if len(m.Descriptors()) != 1 {
		t.Fatal("partial registration")
	}
	for _, bad := range []Descriptor{{}, func() Descriptor { x := d; x.Key = "PRIVATE..field"; return x }(), func() Descriptor { x := d; x.SourceLanguage = "EN"; return x }(), func() Descriptor { x := d; x.Owner = ""; return x }(), func() Descriptor { x := d; x.Origin = "secret"; return x }(), func() Descriptor { x := d; x.Source.Other = "{{call .Secret}}"; return x }()} {
		if bad.Validate() == nil {
			t.Fatal(bad)
		}
	}
	for _, tag := range []string{"", "und", "not_a_tag_!", strings.Repeat("x", 65)} {
		_, e := CanonicalTag(tag)
		want(t, e, ErrInvalid)
	}
	tag, e := CanonicalTag("de-at")
	must(t, e)
	if tag != "de-AT" {
		t.Fatal(tag)
	}
	list := m.Descriptors()
	list[0].Source.Other = "changed"
	if m.Descriptors()[0].Source.Other != d.Source.Other {
		t.Fatal("mutable discovery")
	}
	wg := sync.WaitGroup{}
	for i := range 10 {
		wg.Go(func() { must(t, m.Register(descriptor(fmt.Sprintf("common.key%d", i)))); _ = m.Descriptors() })
	}
	wg.Wait()
	if d.Revision() == descriptor("other.key").Revision() { /* key-independent source revisions are deliberate */
	} else {
		t.Fatal("revision depends on key")
	}
	full := &Metadata{entries: make(map[string]Descriptor)}
	for i := range MaxMessages {
		full.entries[fmt.Sprint(i)] = d
	}
	want(t, full.Register(d), ErrLimit)
}

func TestPublicationSnapshotRequiresPublishAndLoadsCommittedState(t *testing.T) {
	s, m, actor, policy := setup(t)
	d := descriptor("common.save")
	syncOne(t, s, actor, d)
	policy.deny = permissions().Publish
	_, err := s.PublicationSnapshot(t.Context(), actor)
	want(t, err, ErrDenied)
	policy.deny = ""
	snapshot, err := s.PublicationSnapshot(t.Context(), actor)
	must(t, err)
	if snapshot.Version() != m.state.Version {
		t.Fatal("wrong committed version")
	}
	catalog, err := snapshot.Export("en")
	must(t, err)
	if catalog.Messages[d.Key] != d.Source {
		t.Fatal("source missing")
	}
	m.err = ErrUnavailable
	_, err = s.PublicationSnapshot(t.Context(), actor)
	want(t, err, ErrUnavailable)
	m.err = nil
	m.state.Languages["en"] = Language{}
	_, err = s.PublicationSnapshot(t.Context(), actor)
	want(t, err, ErrInvalid)
}
func TestTemplateBoundary(t *testing.T) {
	for _, f := range []Forms{{}, {Other: "{{.Secret.Call}}"}, {Other: "{{range .Items}}oops{{end}}"}, {Other: "\x00"}, {Other: string([]byte{255})}} {
		want(t, ValidateForms(f), ErrInvalid)
	}
	want(t, ValidateForms(Forms{Other: strings.Repeat("a", MaxText+1)}), ErrLimit)
	must(t, ValidateTranslation(Forms{One: "one", Other: "{{.Count}} things"}, Forms{One: "eins", Few: "{{.Count}} wenige", Other: "{{.Count}} Dinge"}))
	want(t, ValidateTranslation(Forms{Other: "{{.Name}}"}, Forms{Other: "{{.Secret}}"}), ErrInvalid)
	want(t, ValidateTranslation(Forms{Other: "x"}, Forms{}), ErrInvalid)
	for _, d := range []Data{{"Value": struct{}{}}, {strings.Repeat("k", 65): 1}, {"a": string([]byte{255})}} {
		want(t, validateData(d), ErrInvalid)
	}
	want(t, validateData(Data{"a": strings.Repeat("x", MaxText+1)}), ErrLimit)
	many := Data{}
	for i := range 65 {
		many[fmt.Sprint(i)] = i
	}
	want(t, validateData(many), ErrLimit)
	must(t, validateData(Data{"a": true, "b": 12, "c": 1.5, "d": "plain"}))
}
func TestSyncAdministrationAndPublishedHistory(t *testing.T) {
	s, m, p, policy := setup(t)
	ctx := t.Context()
	d := descriptor("common.save")
	report, e := s.Sync(ctx, p, metadata(t, d))
	must(t, e)
	if len(report.Added) != 1 || len(report.Missing) != 1 {
		t.Fatal(report)
	}
	v := m.state.Version
	report, e = s.Sync(ctx, p, metadata(t, d))
	must(t, e)
	if len(report.Added) != 0 || m.state.Version != v {
		t.Fatal("not idempotent", report)
	}
	want(t, s.Edit(ctx, p, v+1, d.Key, "de", d.Revision(), Forms{Other: "Speichern {{.Name}}"}), ErrStale)
	want(t, s.Edit(ctx, p, v, d.Key, "de", "old", Forms{Other: "Speichern"}), ErrStale)
	want(t, s.Edit(ctx, p, v, "unknown", "de", d.Revision(), Forms{Other: "Speichern"}), ErrNotFound)
	want(t, s.Edit(ctx, p, v, d.Key, "en", d.Revision(), Forms{Other: "x"}), ErrInvalid)
	want(t, s.Edit(ctx, p, v, d.Key, "zz", d.Revision(), Forms{Other: "x"}), ErrInvalid)
	want(t, s.Edit(ctx, p, v, d.Key, "de", d.Revision(), Forms{Other: "{{.Leak}}"}), ErrInvalid)
	must(t, s.Edit(ctx, p, v, d.Key, "de", d.Revision(), Forms{Other: "Speichern {{.Name}}"}))
	want(t, s.Transition(ctx, p, m.state.Version, d.Key, "de", Published), ErrConflict)
	policy.deny = permissions().Publish
	must(t, s.Transition(ctx, p, m.state.Version, d.Key, "de", Reviewed))
	want(t, s.Transition(ctx, p, m.state.Version, d.Key, "de", Published), ErrDenied)
	policy.deny = ""
	must(t, s.Transition(ctx, p, m.state.Version, d.Key, "de", Published))
	snap, e := NewSnapshot(m.state)
	must(t, e)
	got, e := snap.Translate("de-AT", d.Key, Data{"Name": "Alex"}, nil)
	must(t, e)
	if got != "Speichern Alex" {
		t.Fatal(got)
	}
	must(t, s.Edit(ctx, p, m.state.Version, d.Key, "de", d.Revision(), Forms{Other: "Entwurf {{.Name}}"}))
	snap, e = NewSnapshot(m.state)
	must(t, e)
	got, e = snap.Translate("de", d.Key, Data{"Name": "Alex"}, nil)
	must(t, e)
	if got != "Speichern Alex" {
		t.Fatal("draft replaced approved text", got)
	}
	d.Source.Other = "Save now {{.Name}}"
	report, e = s.Sync(ctx, p, metadata(t, d))
	must(t, e)
	if len(report.Changed) != 1 || len(report.Missing) != 1 {
		t.Fatal(report)
	}
	want(t, s.Transition(ctx, p, m.state.Version, d.Key, "de", Reviewed), ErrStale)
	entries, e := s.List(ctx, p, Filter{Language: "de", Outdated: true, Missing: true, Status: Draft, Limit: 10})
	must(t, e)
	if len(entries) != 1 || !entries[0].Outdated {
		t.Fatal(entries)
	}
	if len(m.state.Changes) != 4 {
		t.Fatal("history missing", len(m.state.Changes))
	}
	report, e = s.Sync(ctx, p, &Metadata{})
	must(t, e)
	if len(report.Obsolete) != 1 || len(m.state.Translations) != 1 {
		t.Fatal(report)
	}
	report, e = s.Sync(ctx, p, metadata(t, d))
	must(t, e)
	if len(report.Restored) != 1 {
		t.Fatal(report)
	}
	changedOwner := d
	changedOwner.Owner = "other"
	_, e = s.Sync(ctx, p, metadata(t, changedOwner))
	want(t, e, ErrConflict)
	renamed := d
	renamed.Key = "common.submit"
	report, e = s.Sync(ctx, p, metadata(t, renamed))
	must(t, e)
	if len(report.Added) != 1 || len(report.Obsolete) != 1 {
		t.Fatal(report)
	}
}
func TestLanguagesRBACAndList(t *testing.T) {
	s, m, p, policy := setup(t)
	ctx := t.Context()
	d := descriptor("common.save")
	syncOne(t, s, p, d)
	want(t, s.SetLanguage(ctx, p, Language{Tag: "bad!?"}), ErrInvalid)
	want(t, s.SetLanguage(ctx, p, Language{Tag: "fr", Name: "French", Enabled: true, Fallback: "bad!?"}), ErrInvalid)
	want(t, s.SetLanguage(ctx, p, Language{Tag: "en", Name: "English", Enabled: false, Default: true}), ErrInvalid)
	must(t, s.SetLanguage(ctx, p, Language{Tag: "de", Name: "Deutsch", Enabled: true, Default: true}))
	langs, e := s.Languages(ctx, p)
	must(t, e)
	if len(langs) != 2 || langs[0].Tag != "de" || !langs[0].Default {
		t.Fatal(langs)
	}
	must(t, s.SetLanguage(ctx, p, Language{Tag: "fr", Name: "French", Enabled: true, Fallback: "de"}))
	want(t, s.SetLanguage(ctx, p, Language{Tag: "de", Name: "Deutsch", Enabled: true, Default: true, Fallback: "fr"}), ErrInvalid)
	for _, f := range []Filter{{}, {Limit: 1001}, {Limit: 1, Offset: -1}, {Limit: 1, Language: "xx"}, {Limit: 1, Missing: true}} {
		_, e := s.List(ctx, p, f)
		if e == nil {
			t.Fatal(f)
		}
	}
	entries, e := s.List(ctx, p, Filter{Limit: 1, Origin: Model})
	must(t, e)
	if len(entries) != 0 {
		t.Fatal(entries)
	}
	entries, e = s.List(ctx, p, Filter{Limit: 1, Owner: "other"})
	must(t, e)
	if len(entries) != 0 {
		t.Fatal(entries)
	}
	entries, e = s.List(ctx, p, Filter{Limit: 1, Offset: 1})
	must(t, e)
	if len(entries) != 0 {
		t.Fatal(entries)
	}
	entries, e = s.List(ctx, p, Filter{Limit: 1, Language: "en", Missing: true})
	must(t, e)
	if len(entries) != 0 {
		t.Fatal(entries)
	}
	for _, permission := range []string{permissions().Read, permissions().Languages, permissions().Sync, permissions().Edit, permissions().Review, permissions().Publish, permissions().Machine} {
		policy.deny = permission
		switch permission {
		case permissions().Read:
			_, e = s.List(ctx, p, Filter{Limit: 1})
			want(t, e, ErrDenied)
			_, e = s.Languages(ctx, p)
			want(t, e, ErrDenied)
		case permissions().Languages:
			want(t, s.SetLanguage(ctx, p, Language{Tag: "fr", Name: "French"}), ErrDenied)
		case permissions().Sync:
			_, e = s.Sync(ctx, p, &Metadata{})
			want(t, e, ErrDenied)
		case permissions().Edit:
			want(t, s.Edit(ctx, p, m.state.Version, d.Key, "de", d.Revision(), d.Source), ErrDenied)
		case permissions().Review:
			want(t, s.Transition(ctx, p, m.state.Version, d.Key, "de", Reviewed), ErrDenied)
		case permissions().Publish:
			want(t, s.Transition(ctx, p, m.state.Version, d.Key, "de", Published), ErrDenied)
		case permissions().Machine:
			_, e = s.Machine(ctx, p, MachineOptions{})
			want(t, e, ErrDenied)
		}
	}
	policy.deny = ""
	_, e = s.Languages(ctx, auth.Principal{})
	want(t, e, rbac.ErrUnauthenticated)
	policy.err = rbac.ErrUnavailable
	_, e = s.Languages(ctx, p)
	want(t, e, rbac.ErrUnavailable)
	policy.err = nil
	m.err = ErrUnavailable
	_, e = s.Languages(ctx, p)
	want(t, e, ErrUnavailable)
	_, e = s.List(ctx, p, Filter{Limit: 1})
	want(t, e, ErrUnavailable)
	_, e = s.Sync(ctx, p, nil)
	want(t, e, ErrInvalid)
	want(t, s.Transition(ctx, p, 0, "a", "de", Draft), ErrInvalid)
}
func TestCatalogFallbackPluralExportAndRefresh(t *testing.T) {
	s, m, p, _ := setup(t)
	ctx := t.Context()
	plural := descriptor("validation.count")
	plural.Source = Forms{One: "One item for {{.Name}}", Other: "{{.Count}} items for {{.Name}}"}
	private := descriptor("internal.label")
	private.Public = false
	syncMetadata := metadata(t, plural, private)
	_, e := s.Sync(ctx, p, syncMetadata)
	must(t, e)
	must(t, s.Edit(ctx, p, m.state.Version, plural.Key, "de", plural.Revision(), Forms{One: "Ein Eintrag für {{.Name}}", Other: "{{.Count}} Einträge für {{.Name}}"}))
	snap, e := NewSnapshot(m.state)
	must(t, e)
	for _, tc := range []struct {
		lang  string
		count int
		want  string
	}{{"de-AT", 1, "One item for Ada"}, {"fr", 3, "3 items for Ada"}} {
		got, e := snap.Translate(tc.lang, plural.Key, Data{"Name": "Ada", "Count": tc.count}, tc.count)
		must(t, e)
		if got != tc.want {
			t.Fatal(got)
		}
	}
	c, e := snap.Export("de-AT")
	must(t, e)
	if len(c.Messages) != 1 || c.MessageLanguages[plural.Key] != "en" {
		t.Fatal(c)
	}
	c.Messages[plural.Key] = Forms{Other: "mutated"}
	c.Languages[0].Name = "changed"
	c2, e := snap.Export("de")
	must(t, e)
	if c2.Messages[plural.Key].Other != plural.Source.Other {
		t.Fatal("mutable catalog")
	}
	got, e := snap.Translate("en", "unknown", nil, nil)
	want(t, e, ErrNotFound)
	if got != "unknown" {
		t.Fatal(got)
	}
	_, e = snap.Translate("bad!?", plural.Key, nil, nil)
	want(t, e, ErrInvalid)
	_, e = snap.Translate("en", plural.Key, nil, 1)
	want(t, e, ErrInvalid)
	_, e = snap.Translate("en", plural.Key, Data{"Name": func() {}}, 1)
	want(t, e, ErrInvalid)
	for _, count := range []any{1.5, strings.Repeat("1", 65), "abc"} {
		_, e = snap.Translate("en", plural.Key, Data{"Name": "x", "Count": 3}, count)
		want(t, e, ErrInvalid)
	}
	_, e = snap.Export("bad!?")
	want(t, e, ErrInvalid)
	a, e := New(snap)
	must(t, e)
	b, e := New(snap)
	must(t, e)
	must(t, s.Transition(ctx, p, m.state.Version, plural.Key, "de", Reviewed))
	must(t, s.Transition(ctx, p, m.state.Version, plural.Key, "de", Published))
	must(t, a.Refresh(ctx, m))
	if a.Snapshot().Version() == b.Snapshot().Version() {
		t.Fatal("implicit cross-instance update")
	}
	must(t, b.Refresh(ctx, m))
	if a.Snapshot().Version() != b.Snapshot().Version() {
		t.Fatal("refresh inconsistent")
	}
	wg := sync.WaitGroup{}
	for range 10 {
		wg.Go(func() {
			for range 50 {
				current := a.Snapshot()
				got, e := current.Translate("de", plural.Key, Data{"Name": "Ada", "Count": 2}, 2)
				must(t, e)
				if got != "2 Einträge für Ada" {
					t.Error(got)
				}
			}
		})
	}
	wg.Go(func() {
		for range 10 {
			must(t, a.Refresh(ctx, m))
		}
	})
	wg.Wait()
	old := m.state.Version
	m.state.Version = 0
	want(t, a.Refresh(ctx, m), ErrStale)
	m.state.Version = old
	m.err = ErrUnavailable
	want(t, a.Refresh(ctx, m), ErrUnavailable)
	if a.Snapshot().Version() != old {
		t.Fatal("lost last good snapshot")
	}
	m.err = nil
	want(t, a.Refresh(ctx, nil), ErrInvalid)
	m.state.Languages["en"] = Language{}
	want(t, a.Refresh(ctx, m), ErrInvalid)
	_, e = New(nil)
	want(t, e, ErrInvalid)
	_, e = NewSnapshot(EmptyState())
	want(t, e, ErrInvalid)
}
