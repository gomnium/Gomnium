// Package systemtext provides optional English and German defaults for common
// interface labels. Applications choose whether to import this bundle.
package systemtext

import (
	_ "embed"
	"encoding/json"
	"strings"

	"github.com/gomnium/gomnium/locale"
)

//go:embed messages.json
var defaults []byte

// Import fills missing system messages, preserving host definitions. It uses
// English as the source language and supplies German where already installed.
func Import(s *locale.State) error {
	if s == nil || s.Languages == nil || s.Messages == nil || s.Translations == nil {
		return locale.ErrInvalid
	}
	var dict map[string]map[string]string
	if err := json.Unmarshal(defaults, &dict); err != nil {
		return err
	}
	if _, ok := s.Languages["de"]; !ok {
		delete(dict, "de")
	}
	for key := range s.Messages {
		for _, d := range dict {
			delete(d, key)
		}
	}
	if len(dict["en"]) == 0 {
		return nil
	}
	if err := locale.ImportBundle(s, "gomnium", "en", dict); err != nil {
		return err
	}
	for key := range dict["en"] {
		m := s.Messages[key]
		m.Origin, m.External = locale.System, true
		if strings.HasPrefix(key, "actions.") {
			m.Owner = "common"
		}
		s.Messages[key] = m
	}
	return nil
}
