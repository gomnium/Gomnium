package generate

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/gomnium/gomnium/locale"
	"github.com/gomnium/gomnium/orm"
)

// ModelLocalization is associated build-time presentation text. IDs are authored
// stable identities, independent of table, column and Go names. Moving a model
// between files in its package does not change generated identifiers.
type ModelLocalization struct {
	ID, Language, Title, Description string
	Public, External                 bool
	// DiscoverFields inventories all supported readable, non-sensitive scalars.
	// Derived entries remain private and external-translation-ineligible unless
	// their Fields override explicitly permits them. Existing explicit mode is
	// unchanged when this is false.
	DiscoverFields bool
	Fields         map[string]FieldLocalization // discovered Go scalar names
}
type FieldLocalization struct {
	// Values supplies source-language choice labels; choices themselves remain ORM-owned.
	Values           map[string]string
	ID, Label, Help  string
	Public, External bool
	Exclude          bool
}

func (g *graph) localize(m model, meta *ModelLocalization) error {
	if meta == nil {
		return nil
	}
	// Relationships share the same stable label registration path, without
	// recursively discovering their targets or loading any related values.
	inventoryFields := slices.Clone(m.Fields)
	for _, r := range m.Relations {
		tags := map[string]string{}
		if r.Private {
			tags["sensitive"] = ""
		}
		inventoryFields = append(inventoryFields, field{Name: r.Name, Key: r.PublicID, Tags: tags, Private: r.Private, Exposure: r.Exposure})
	}
	// Copy the associated policy before deriving defaults; generation never
	// mutates application-owned options or invents a second model definition.
	if g.ModelIDs == nil {
		g.ModelIDs = map[string]string{}
	}
	g.ModelIDs[m.Name] = meta.ID
	copy := *meta
	meta = &copy
	if meta.DiscoverFields && meta.Title == "" {
		meta.Title = defaultLabel(m.Name)
	}
	add := func(key, text string, public, external bool) error {
		d := locale.Descriptor{Key: key, SourceLanguage: meta.Language, Source: locale.Forms{Other: text}, Origin: locale.Model, Owner: meta.ID, Public: public, External: external}
		if e := d.Validate(); e != nil {
			return fmt.Errorf("orm: invalid localization %s: %w", key, e)
		}
		if slices.ContainsFunc(g.Descriptors, func(v locale.Descriptor) bool { return v.Key == key }) {
			return fmt.Errorf("orm: duplicate localization %s", key)
		}
		g.Descriptors = append(g.Descriptors, d)
		return nil
	}
	if e := add("models."+meta.ID+".title", meta.Title, meta.Public, meta.External); e != nil {
		return e
	}
	if meta.Description != "" {
		if e := add("models."+meta.ID+".description", meta.Description, meta.Public, meta.External); e != nil {
			return e
		}
	}
	for name, override := range meta.Fields {
		i := slices.IndexFunc(inventoryFields, func(v field) bool { return v.Name == name })
		if i < 0 || !override.Exclude && (inventoryFields[i].Private || inventoryFields[i].Writeonly || has(inventoryFields[i].Tags, "sensitive")) {
			return fmt.Errorf("orm: ineligible localization field %s.%s", m.Name, name)
		}
	}
	ids := map[string]bool{}
	for _, scalar := range inventoryFields {
		f, configured := meta.Fields[scalar.Name]
		if f.Exclude || !configured && (!meta.DiscoverFields || scalar.Private || scalar.Writeonly || has(scalar.Tags, "sensitive")) {
			continue
		}
		if scalar.Exposure == orm.Protected {
			f.Public, f.External = false, false
		}
		if meta.DiscoverFields {
			if f.ID == "" {
				f.ID = scalar.Key
			}
			if f.Label == "" {
				f.Label = defaultLabel(scalar.Name)
			}
		}
		if ids[f.ID] {
			return fmt.Errorf("orm: duplicate localization field %s.%s", m.Name, scalar.Name)
		}
		ids[f.ID] = true
		prefix := "models." + meta.ID + ".fields." + f.ID
		if g.LabelKeys == nil {
			g.LabelKeys = map[string]string{}
			g.PublicIDs = map[string]string{}
		}
		g.LabelKeys[m.Name+"."+scalar.Name] = prefix + ".label"
		g.PublicIDs[m.Name+"."+scalar.Name] = f.ID
		if e := add(prefix+".label", f.Label, meta.Public && f.Public, meta.External && f.External); e != nil {
			return e
		}
		for value := range f.Values {
			if !slices.Contains(scalar.Values, value) {
				return fmt.Errorf("orm: unknown localization choice")
			}
		}
		for _, value := range scalar.Values {
			if scalar.ValueLabelKeys[value] != "" {
				continue
			}
			key := prefix + ".values." + value
			label := f.Values[value]
			if label == "" {
				label = defaultLabel(value)
			}
			if e := add(key, label, meta.Public && f.Public, meta.External && f.External); e != nil {
				return e
			}
			scalar.ValueLabelKeys[value] = key
		}
		if f.Help != "" {
			if e := add(prefix+".help", f.Help, meta.Public && f.Public, meta.External && f.External); e != nil {
				return e
			}
		}
	}
	return nil
}

func defaultLabel(name string) string {
	words := []rune(strings.ReplaceAll(snake(name), "_", " "))
	if len(words) > 0 {
		words[0] = unicode.ToUpper(words[0])
	}
	return string(words)
}
