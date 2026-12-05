package filesystem

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/gomnium/gomnium/locale"
)

type testCatalogStore struct{ state locale.State }

func (s *testCatalogStore) Load(context.Context) (locale.State, error) { return s.state.Clone(), nil }
func (s *testCatalogStore) Update(_ context.Context, update func(*locale.State) error) error {
	next := s.state.Clone()
	if err := update(&next); err != nil {
		return err
	}
	if err := next.Validate(); err != nil {
		return err
	}
	next.Version++
	s.state = next
	return nil
}

func TestCatalogPublicationWithoutPlugin(t *testing.T) {
	ctx := t.Context()
	source, err := locale.ReadDictionaries(fstest.MapFS{
		"publication.json": {Data: []byte(`{"default":"en","revision":7}`)},
		"en.json":          {Data: []byte(`{"name":"English","messages":{"stock.label":"In stock"}}`)},
		"de.json":          {Data: []byte(`{"name":"Deutsch","messages":{"stock.label":"Auf Lager"}}`)},
	}, locale.DictionaryOptions{Owner: "stock"})
	must(t, err)
	store := &testCatalogStore{locale.EmptyState()}
	dir := t.TempDir()
	c := Catalog{Directory: dir, Editor: locale.Editor{Store: store}, Source: func() (locale.State, error) { return source, nil }}
	meta := []locale.Descriptor{
		{Key: "stock.label", SourceLanguage: "en", Source: locale.Forms{Other: "Label"}, Owner: "stock", Origin: locale.Model, Description: "Availability", Public: true},
		{Key: "stock.private", Source: locale.Forms{Other: "Internal"}},
	}
	must(t, c.Initialize(ctx, meta))
	tags, err := Languages(dir)
	must(t, err)
	if !slices.Equal(tags, []string{"de", "en"}) {
		t.Fatal(tags)
	}
	m := store.state.Messages["stock.label"]
	if m.Source.Other != "In stock" || m.Origin != locale.Model || source.Messages["stock.label"].Origin != locale.Application {
		t.Fatal("source or metadata lost")
	}
	pair := locale.Pair{Key: "stock.label", Language: "de"}
	if store.state.Translations[pair].PublishedRevision != m.Revision {
		t.Fatal("initial copy no longer matches")
	}
	if _, ok := store.state.Messages["stock.private"]; ok {
		t.Fatal("private descriptor imported")
	}
	must(t, c.Editor.Save(ctx, "operator", store.state.Version, "de", "stock.label", locale.Forms{Other: "Verfügbar"}))
	must(t, c.Initialize(ctx, meta))
	if store.state.Translations[pair].Published.Other != "Verfügbar" {
		t.Fatal("operator edit lost")
	}
	must(t, c.Editor.Save(ctx, "operator", store.state.Version, "de", "stock.label", locale.Forms{}))
	must(t, c.Initialize(ctx, meta))
	if store.state.Translations[pair].PublishedRevision != "" {
		t.Fatal("clear lost")
	}
	store.state.Version = 1 << 53
	want(t, c.Publish(ctx), locale.ErrLimit)
}

func TestLanguagesRejectsMalformedOrOversizedManifest(t *testing.T) {
	dir := t.TempDir()
	_, err := Languages(dir)
	want(t, err, os.ErrNotExist)
	path := filepath.Join(dir, "manifest.json")
	must(t, os.WriteFile(path, []byte(`{"catalogs":{"en":{}}}`), 0600))
	_, err = Languages(dir)
	want(t, err, locale.ErrConflict)
	must(t, os.WriteFile(path, bytes.Repeat([]byte(" "), MaxManifestBytes+1), 0600))
	_, err = Languages(dir)
	want(t, err, locale.ErrLimit)
}
