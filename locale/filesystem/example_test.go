package filesystem_test

import (
	"context"
	"fmt"
	"os"

	"github.com/gomnium/gomnium/locale"
	"github.com/gomnium/gomnium/locale/filesystem"
)

func ExamplePublisher_Publish() {
	directory, err := os.MkdirTemp("", "locale-publication-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(directory)
	root, err := os.OpenRoot(directory)
	if err != nil {
		panic(err)
	}
	defer root.Close()
	state := locale.EmptyState()
	state.Version = 12
	state.Languages["en"] = locale.Language{Tag: "en", Name: "English", Enabled: true, Default: true}
	d := locale.Descriptor{Key: "common.save", SourceLanguage: "en", Source: locale.Forms{Other: "Save"}, Origin: locale.Application, Owner: "common", Public: true}
	state.Messages[d.Key] = locale.Message{Descriptor: d, Revision: d.Revision()}
	snapshot, err := locale.NewSnapshot(state)
	if err != nil {
		panic(err)
	}
	publisher, err := filesystem.New(root)
	if err != nil {
		panic(err)
	}
	manifest, err := publisher.Publish(context.Background(), snapshot)
	if err != nil {
		panic(err)
	}
	fmt.Println(manifest.Format, manifest.Revision, len(manifest.Catalogs))
	// Output: gomnium.locale.v1 12 1
}
