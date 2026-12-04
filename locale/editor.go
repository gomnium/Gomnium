package locale

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"
)

// Editor is a trusted host capability for a combined edit, review and publish
// workflow. Expose it only to operators authorized for all three operations.
type Editor struct{ Store Store }
type EditorLanguage struct {
	Language
	Total      int `json:"total"`
	Translated int `json:"translated"`
}
type EditorEntry struct {
	Key        string `json:"key"`
	Owner      string `json:"owner"`
	Origin     Origin `json:"origin"`
	Source     Forms  `json:"source"`
	Value      Forms  `json:"value"`
	Missing    bool   `json:"missing"`
	CanSuggest bool   `json:"canSuggest"`
}
type EditorView struct {
	Version   uint64           `json:"version,string"`
	Languages []EditorLanguage `json:"languages"`
	Entries   []EditorEntry    `json:"entries"`
}

func (e Editor) View(ctx context.Context, tag string) (EditorView, error) {
	state, err := e.Store.Load(ctx)
	if err != nil {
		return EditorView{}, err
	}
	out := EditorView{Version: state.Version, Languages: []EditorLanguage{}, Entries: []EditorEntry{}}
	keys := slices.Sorted(maps.Keys(state.Messages))
	for _, lang := range slices.Sorted(maps.Keys(state.Languages)) {
		l := EditorLanguage{Language: state.Languages[lang]}
		for _, key := range keys {
			m := state.Messages[key]
			if !m.Public || m.Obsolete {
				continue
			}
			tr := state.Translations[Pair{key, lang}]
			present := tr.PublishedRevision == m.Revision
			l.Total++
			if present || lang == m.SourceLanguage {
				l.Translated++
			}
			if tag == lang || (tag == "" && l.Default) {
				v := tr.Published
				if !present {
					v = Forms{}
					if lang == m.SourceLanguage {
						v = m.Source
					}
				}
				out.Entries = append(out.Entries, EditorEntry{key, m.Owner, m.Origin, m.Source, v, !present && lang != m.SourceLanguage, m.External && lang != m.SourceLanguage})
			}
		}
		out.Languages = append(out.Languages, l)
	}
	return out, nil
}

// Sync imports source definitions and initial translations. Edited translations survive subsequent syncs.
func (e Editor) Sync(ctx context.Context, src State) error {
	return e.Store.Update(ctx, func(s *State) error {
		for k, l := range src.Languages {
			if _, ok := s.Languages[k]; !ok {
				s.Languages[k] = l
			}
		}
		for k, m := range src.Messages {
			if m.Public {
				s.Messages[k] = m
			}
		}
		for pair, t := range src.Translations {
			if _, ok := s.Translations[pair]; !ok {
				if t.UpdatedAt.IsZero() {
					t.UpdatedAt = time.Now().UTC().Truncate(time.Microsecond)
				}
				s.Translations[pair] = t
			}
		}
		for k, m := range s.Messages {
			if _, found := src.Messages[k]; !found && m.Public {
				m.Obsolete = true
				s.Messages[k] = m
			}
		}
		return nil
	})
}
func (e Editor) Add(ctx context.Context, tag, name string) error {
	canonical, err := CanonicalTag(tag)
	if err != nil || name == "" {
		return ErrInvalid
	}
	return e.Store.Update(ctx, func(s *State) error {
		if _, ok := s.Languages[canonical]; ok {
			return ErrConflict
		}
		fallback := ""
		for _, l := range s.Languages {
			if l.Default {
				fallback = l.Tag
			}
		}
		if fallback == "" {
			return ErrInvalid
		}
		s.Languages[canonical] = Language{Tag: canonical, Name: name, Enabled: true, Fallback: fallback}
		return nil
	})
}
func (e Editor) Save(ctx context.Context, actor string, version uint64, tag, key string, value Forms) error {
	return e.Store.Update(ctx, func(s *State) error {
		if actor == "" {
			return ErrDenied
		}
		if version != s.Version {
			return ErrStale
		}
		m, ok := s.Messages[key]
		if !ok || m.Obsolete || !m.Public {
			return ErrNotFound
		}
		if l, ok := s.Languages[tag]; !ok || !l.Enabled {
			return ErrNotFound
		}
		// A cleared override keeps its row and audit trail, so source sync cannot re-seed it.
		if !slices.ContainsFunc(formValues(value), func(v string) bool { return strings.TrimSpace(v) != "" }) {
			pair := Pair{key, tag}
			tr, exists := s.Translations[pair]
			if !exists || tr.PublishedRevision == "" {
				return nil
			}
			tr.Status, tr.Published, tr.PublishedRevision = Draft, Forms{}, ""
			tr.UpdatedAt = time.Now().UTC().Truncate(time.Microsecond)
			s.Translations[pair] = tr
			s.Changes = append(s.Changes, Change{Translation: tr, Actor: actor, Action: "edit", At: tr.UpdatedAt})
			return nil
		}
		if err := ValidateTranslation(m.Source, value); err != nil {
			return err
		}
		tr := Translation{Key: key, Language: tag, Content: value, Published: value, Revision: m.Revision, PublishedRevision: m.Revision, Status: Published, UpdatedAt: time.Now().UTC().Truncate(time.Microsecond)}
		s.Translations[Pair{key, tag}] = tr
		s.Changes = append(s.Changes, Change{Translation: tr, Actor: actor, Action: "published", At: tr.UpdatedAt})
		return nil
	})
}

// Suggest translates one eligible source message without writing the editor state.
// The caller supplies its authorized editor capability and a configured provider.
func (e Editor) Suggest(ctx context.Context, provider MachineProvider, tag, key string, version uint64) (Forms, error) {
	if nilValue(provider) {
		return Forms{}, ErrUnavailable
	}
	state, err := e.Store.Load(ctx)
	if err != nil {
		return Forms{}, err
	}
	if version != state.Version {
		return Forms{}, ErrStale
	}
	m, ok := state.Messages[key]
	if !ok || !m.Public || !m.External || m.Obsolete {
		return Forms{}, ErrDenied
	}
	if !state.Languages[tag].Enabled || tag == m.SourceLanguage {
		return Forms{}, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	results, err := provider.Translate(ctx, Batch{Source: m.SourceLanguage, Target: tag, Messages: []MachineMessage{{key, m.Revision, m.Source}}, MaxResponseBytes: 65536})
	if err != nil {
		return Forms{}, ErrUnavailable
	}
	if len(results) != 1 || results[0].Key != key || ValidateTranslation(m.Source, results[0].Content) != nil {
		return Forms{}, ErrInvalid
	}
	return results[0].Content, nil
}
