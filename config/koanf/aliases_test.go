package koanf_test

import (
	"testing"

	"github.com/gomnium/gomnium/config"
	"github.com/gomnium/gomnium/config/koanf"
)

func TestAutomaticEnvironmentOverridesConfiguredDatabaseAlias(t *testing.T) {
	type connection struct {
		Options map[string]any `koanf:"options"`
	}
	type settings struct {
		Connections map[string]connection `koanf:"connections"`
	}
	path := file(t, "settings.json", `{"connections":{"main":{"options":{"url":"main-file"}},"people":{"options":{"url":"people-file","schema":"public"}}}}`)
	values := map[string]string{
		"GOMNIUM_CONNECTIONS__PEOPLE__OPTIONS__URL":    "people-env",
		"GOMNIUM_CONNECTIONS__PEOPLE__OPTIONS__SCHEMA": "people-schema",
		"GOMNIUM_CONNECTIONS__OTHER__OPTIONS__URL":     "must-not-create",
		"EXPLICIT_PEOPLE_URL":                          "explicit-env",
	}
	for _, tc := range []struct {
		name     string
		explicit map[string]string
		whole    string
		url      string
		schema   string
	}{
		{name: "automatic", url: "people-env", schema: "people-schema"},
		{name: "explicit binding wins", explicit: map[string]string{"EXPLICIT_PEOPLE_URL": "connections.people.options.url"}, url: "explicit-env", schema: "people-schema"},
		{name: "whole map wins", whole: `{"people":{"options":{"url":"whole-map"}}}`, url: "whole-map", schema: "public"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := koanf.New(koanf.Options{
				Files: []koanf.File{{Path: path}}, EnvPrefix: "GOMNIUM", Env: tc.explicit,
				LookupEnv: func(name string) (string, bool) {
					if name == "GOMNIUM_CONNECTIONS" && tc.whole != "" {
						return tc.whole, true
					}
					if name == "GOMNIUM_CONNECTIONS__OTHER__OPTIONS__URL" {
						t.Fatal("looked up a database alias absent from the source")
					}
					v, ok := values[name]
					return v, ok
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			cfg, err := config.Load[settings](p, nil)
			if err != nil {
				t.Fatal(err)
			}
			equal(t, cfg.Connections["people"].Options["url"], any(tc.url))
			equal(t, cfg.Connections["people"].Options["schema"], any(tc.schema))
			equal(t, cfg.Connections["main"].Options["url"], any("main-file"))
			equal(t, len(cfg.Connections), 2)
		})
	}
}
