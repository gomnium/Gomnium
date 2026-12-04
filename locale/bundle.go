package locale

// ImportBundle merges an optional plugin's public messages into a host catalog.
// The source dictionary defines the keys. Other languages may be partial.
func ImportBundle(target *State, owner, source string, languages map[string]map[string]string) error {
	if target == nil || len(languages[source]) == 0 {
		return ErrInvalid
	}
	s := target.Clone()
	for tag := range languages {
		if _, ok := s.Languages[tag]; !ok {
			fallback := ""
			for _, l := range s.Languages {
				if l.Default {
					fallback = l.Tag
				}
			}
			if fallback == "" {
				return ErrInvalid
			}
			s.Languages[tag] = Language{Tag: tag, Name: tag, Enabled: true, Fallback: fallback}
		}
	}
	for key, text := range languages[source] {
		d := Descriptor{Key: key, SourceLanguage: source, Source: Forms{Other: text}, Origin: Plugin, Owner: owner, Public: true}
		if existing, exists := s.Messages[key]; exists {
			if existing.Origin != Plugin {
				continue
			} // Explicit host definitions take precedence.
			return ErrConflict
		}
		s.Messages[key] = Message{Descriptor: d, Revision: d.Revision()}
	}
	for tag, dict := range languages {
		if tag == source {
			continue
		}
		for key, text := range dict {
			if _, known := languages[source][key]; !known {
				return ErrInvalid
			}
			m := s.Messages[key]
			if _, exists := s.Translations[Pair{key, tag}]; exists {
				continue
			}
			forms := Forms{Other: text}
			s.Translations[Pair{key, tag}] = Translation{Key: key, Language: tag, Status: Published, Revision: m.Revision, PublishedRevision: m.Revision, Content: forms, Published: forms}
		}
	}
	if err := s.Validate(); err != nil {
		return err
	}
	*target = s
	return nil
}
