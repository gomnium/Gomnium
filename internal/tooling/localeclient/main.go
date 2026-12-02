// Command localeclient produces server-rendered fixtures and an actual filesystem
// publication for the separate neutral client contract suite. No DB is used.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"log"
	"os"
	"path/filepath"

	"github.com/gomnium/gomnium/locale"
	"github.com/gomnium/gomnium/locale/filesystem"
)

type vector struct {
	Language string      `json:"language"`
	Key      string      `json:"key"`
	Data     locale.Data `json:"data"`
	Count    any         `json:"count"`
	Expected string      `json:"expected"`
	Error    bool        `json:"error"`
}

func main() {
	out := flag.String("output", "", "existing explicit fixture output directory")
	flag.Parse()
	if err := run(*out); err != nil {
		log.Fatal(err)
	}
}
func run(output string) error {
	s := locale.EmptyState()
	s.Version = 7
	for _, l := range []locale.Language{{Tag: "en", Name: "English", Enabled: true, Default: true}, {Tag: "de", Name: "Deutsch", Enabled: true, Fallback: "en"}, {Tag: "ru", Name: "Русский", Enabled: true, Fallback: "en"}, {Tag: "ar", Name: "العربية", Enabled: true, Fallback: "en"}} {
		s.Languages[l.Tag] = l
	}
	definitions := []locale.Descriptor{
		{Key: "common.items", SourceLanguage: "en", Source: locale.Forms{One: "One item for {{.Name}}", Other: "{{.Count}} items for {{.Name}}"}, Origin: locale.Application, Owner: "common", Public: true},
		{Key: "common.literal", SourceLanguage: "en", Source: locale.Forms{Other: "A | B {literal} @:linked <b> 🐈 \u2028 {{.Name}}"}, Origin: locale.Application, Owner: "common", Public: true},
		{Key: "common.incomplete", SourceLanguage: "en", Source: locale.Forms{One: "One {{.Name}}", Other: "{{.Count}} objects {{.Name}}"}, Origin: locale.Application, Owner: "common", Public: true},
	}
	for _, d := range definitions {
		s.Messages[d.Key] = locale.Message{Descriptor: d, Revision: d.Revision()}
	}
	for lang, f := range map[string]locale.Forms{
		"ru": {One: "{{.Count}} предмет {{.Name}}", Few: "{{.Count}} предмета {{.Name}}", Many: "{{.Count}} предметов {{.Name}}", Other: "{{.Count}} предмета {{.Name}}"},
		"ar": {Zero: "صفر {{.Name}}", One: "واحد {{.Name}}", Two: "اثنان {{.Name}}", Few: "{{.Count}} قليل {{.Name}}", Many: "{{.Count}} كثير {{.Name}}", Other: "{{.Count}} عنصر {{.Name}}"},
	} {
		d := definitions[0]
		s.Translations[locale.Pair{Key: d.Key, Language: lang}] = locale.Translation{Key: d.Key, Language: lang, Content: f, Published: f, Status: locale.Published, Revision: d.Revision(), PublishedRevision: d.Revision()}
	}
	incomplete := definitions[2]
	f := locale.Forms{Other: "{{.Count}} incomplete {{.Name}}"}
	s.Translations[locale.Pair{Key: incomplete.Key, Language: "ru"}] = locale.Translation{Key: incomplete.Key, Language: "ru", Content: f, Published: f, Status: locale.Published, Revision: incomplete.Revision(), PublishedRevision: incomplete.Revision()}
	snapshot, err := locale.NewSnapshot(s)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(output)
	if err != nil {
		return err
	}
	defer root.Close()
	publisher, err := filesystem.New(root)
	if err != nil {
		return err
	}
	if _, err = publisher.Publish(context.Background(), snapshot); err != nil {
		return err
	}
	// A second actual publication verifies browser reload and revision behavior.
	s.Version++
	literal := s.Messages["common.literal"]
	literal.Source.Other = "Updated 🐈 {{.Name}}"
	literal.Revision = literal.Descriptor.Revision()
	s.Messages[literal.Key] = literal
	next, err := locale.NewSnapshot(s)
	if err != nil {
		return err
	}
	if err = root.Mkdir("next", 0755); err != nil {
		return err
	}
	nextRoot, err := root.OpenRoot("next")
	if err != nil {
		return err
	}
	defer nextRoot.Close()
	nextPublisher, err := filesystem.New(nextRoot)
	if err != nil {
		return err
	}
	if _, err = nextPublisher.Publish(context.Background(), next); err != nil {
		return err
	}
	vectors := []vector{}
	for _, language := range []string{"en", "de", "ru", "ar"} {
		for _, count := range []any{0, 1, 2, 3, 5, 11, 21, 100, "1.0", "1.5", "0.00", nil} {
			data := locale.Data{"Name": "Ada <&> 🐈", "Count": count}
			if count == nil {
				data["Count"] = "unspecified"
			}
			text, err := snapshot.Translate(language, "common.items", data, count)
			vectors = append(vectors, vector{language, "common.items", data, count, text, err != nil})
		}
	}
	for _, test := range []vector{{Language: "de", Key: "common.literal", Data: locale.Data{"Name": "<script>&\"'"}}, {Language: "ru", Key: "common.incomplete", Data: locale.Data{"Name": "Ada", "Count": 1}, Count: 1}} {
		test.Expected, err = snapshot.Translate(test.Language, test.Key, test.Data, test.Count)
		test.Error = err != nil
		vectors = append(vectors, test)
	}
	data, err := json.MarshalIndent(vectors, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(output, "vectors.json"), data, 0600)
}
