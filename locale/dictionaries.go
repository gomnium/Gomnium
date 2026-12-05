package locale

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"strings"
)

// DictionaryOptions describes public application copy. External permits
// machine translation. Classify can override the application origin and owner
// for a key. Bundles supply defaults before language overrides are applied.
type DictionaryOptions struct {
	Owner    string
	External bool
	Classify func(key string) (Origin, string)
	Bundles  []func(*State) error
}

// ReadDictionaries loads trusted application assets from an embedded or
// directory filesystem. publication.json declares default and revision, and
// each <tag>.json contains name and a messages map of key to text.
func ReadDictionaries(files fs.FS, opts DictionaryOptions) (State, error) {
	if files == nil {
		return State{}, ErrInvalid
	}
	read := func(path string, dst any) error {
		raw, err := fs.ReadFile(files, path)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(raw, dst); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		return nil
	}
	var config struct {
		Default  string
		Revision uint64
	}
	if err := read("publication.json", &config); err != nil {
		return State{}, err
	}
	paths, err := fs.Glob(files, "*.json")
	if err != nil {
		return State{}, err
	}
	state := EmptyState()
	state.Version = config.Revision
	dictionaries := map[string]map[string]string{}
	for _, path := range paths {
		if path == "publication.json" {
			continue
		}
		tag := strings.TrimSuffix(path, ".json")
		var d struct {
			Name     string
			Messages map[string]string
		}
		if err := read(path, &d); err != nil {
			return State{}, err
		}
		l := Language{Tag: tag, Name: d.Name, Default: tag == config.Default, Enabled: true}
		if !l.Default {
			l.Fallback = config.Default
		}
		state.Languages[tag] = l
		dictionaries[tag] = d.Messages
	}
	if _, ok := dictionaries[config.Default]; !ok {
		return State{}, fmt.Errorf("missing default dictionary: %w", ErrInvalid)
	}
	for key, text := range dictionaries[config.Default] {
		d := Descriptor{Key: key, SourceLanguage: config.Default, Source: Forms{Other: text}, Origin: Application, Owner: opts.Owner, Public: true, External: opts.External}
		if opts.Classify != nil {
			if origin, owner := opts.Classify(key); origin != "" {
				d.Origin, d.Owner = origin, owner
			}
		}
		state.Messages[key] = Message{Descriptor: d, Revision: d.Revision()}
	}
	for _, bundle := range opts.Bundles {
		if bundle != nil {
			if err := bundle(&state); err != nil {
				return State{}, err
			}
		}
	}
	for tag, dict := range dictionaries {
		if tag == config.Default {
			continue
		}
		for key, text := range dict {
			msg, ok := state.Messages[key]
			if !ok {
				return State{}, fmt.Errorf("%s: unknown source key %q: %w", tag, key, ErrInvalid)
			}
			f := Forms{Other: text}
			state.Translations[Pair{key, tag}] = Translation{Key: key, Language: tag, Revision: msg.Revision, PublishedRevision: msg.Revision, Status: Published, Content: f, Published: f}
		}
	}
	if err := state.Validate(); err != nil {
		return State{}, err
	}
	return state, nil
}
