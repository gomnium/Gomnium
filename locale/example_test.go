package locale_test

import (
	"fmt"
	"github.com/gomnium/gomnium/locale"
)

func ExampleSnapshot_Translate() {
	metadata := &locale.Metadata{}
	err := metadata.Register(locale.Descriptor{Key: "common.save", SourceLanguage: "en", Source: locale.Forms{Other: "Save {{.Name}}"}, Origin: locale.Application, Owner: "common", Public: true})
	if err != nil {
		panic(err)
	}
	state := locale.EmptyState()
	state.Languages["en"] = locale.Language{Tag: "en", Name: "English", Enabled: true, Default: true}
	for _, d := range metadata.Descriptors() {
		state.Messages[d.Key] = locale.Message{Descriptor: d, Revision: d.Revision()}
	}
	snapshot, err := locale.NewSnapshot(state)
	if err != nil {
		panic(err)
	}
	text, err := snapshot.Translate("en-US", "common.save", locale.Data{"Name": "Ada"}, nil)
	if err != nil {
		panic(err)
	}
	fmt.Println(text)
	// Output: Save Ada
}
