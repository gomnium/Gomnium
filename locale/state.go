package locale

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

type Language struct {
	Tag      string `json:"tag"`
	Name     string `json:"name"`
	Enabled  bool   `json:"enabled"`
	Default  bool   `json:"default"`
	Fallback string `json:"fallback,omitempty"`
}
type Status string

const (
	Draft     Status = "draft"
	Reviewed  Status = "reviewed"
	Published Status = "published"
)

type Message struct {
	Descriptor
	Revision string
	Obsolete bool
}

// Translation keeps working and approved content separately. Outdated is derived
// by comparing each revision with Message.Revision, never by erasing content.
type Translation struct {
	Key, Language     string
	Content           Forms
	Status            Status
	Revision          string
	Machine           string
	Published         Forms
	PublishedRevision string
	UpdatedAt         time.Time
}
type Change struct {
	Translation Translation
	Action      string
	Actor       string
	At          time.Time
}
type Pair struct{ Key, Language string }

// State is a trusted persistence boundary, never a public catalog DTO. Stores
// serialize Update across processes, commit atomically, and detach all returned
// values. Changes is append-only within an update; retained history is stored
// separately and is not loaded with every catalog. Callbacks must not retain it.
type State struct {
	Version      uint64
	Languages    map[string]Language
	Messages     map[string]Message
	Translations map[Pair]Translation
	Changes      []Change
}
type Store interface {
	Load(context.Context) (State, error)
	Update(context.Context, func(*State) error) error
}

func EmptyState() State {
	return State{Languages: map[string]Language{}, Messages: map[string]Message{}, Translations: map[Pair]Translation{}}
}
func (s State) Clone() State {
	s.Languages = maps.Clone(s.Languages)
	s.Messages = maps.Clone(s.Messages)
	s.Translations = maps.Clone(s.Translations)
	s.Changes = slices.Clone(s.Changes)
	return s
}

// Validate checks catalog invariants before commit and before snapshot loading.
func (s State) Validate() error {
	if len(s.Messages) > MaxMessages || len(s.Languages) > MaxLanguages || len(s.Translations) > MaxTranslations {
		return ErrLimit
	}
	defaults := 0
	bytes := 0
	for tag, l := range s.Languages {
		canonical, e := CanonicalTag(tag)
		if e != nil || canonical != tag || l.Tag != tag || l.Name == "" || len(l.Name) > 256 || !utf8.ValidString(l.Name) || strings.ContainsRune(l.Name, 0) {
			return ErrInvalid
		}
		if l.Default {
			defaults++
			if !l.Enabled {
				return ErrInvalid
			}
		}
		seen := map[string]bool{tag: true}
		for f := l.Fallback; f != ""; {
			next, ok := s.Languages[f]
			if !ok || seen[f] || l.Enabled && !next.Enabled {
				return ErrInvalid
			}
			seen[f] = true
			f = next.Fallback
		}
	}
	if len(s.Languages) > 0 && defaults != 1 {
		return ErrInvalid
	}
	for key, m := range s.Messages {
		for _, v := range formValues(m.Source) {
			bytes += len(v)
		}
		bytes += len(m.Description) + len(key)
		if key != m.Key || m.Validate() != nil || m.Revision != m.Descriptor.Revision() {
			return ErrInvalid
		}
		if _, ok := s.Languages[m.SourceLanguage]; !ok {
			return ErrInvalid
		}
	}
	for p, t := range s.Translations {
		for _, v := range formValues(t.Content) {
			bytes += len(v)
		}
		for _, v := range formValues(t.Published) {
			bytes += len(v)
		}
		m, ok := s.Messages[p.Key]
		if !ok || t.Key != p.Key || t.Language != p.Language {
			return ErrInvalid
		}
		if _, ok := s.Languages[p.Language]; !ok {
			return ErrInvalid
		}
		if t.Status != Draft && t.Status != Reviewed && t.Status != Published {
			return ErrInvalid
		}
		if ValidateForms(t.Content) != nil || len(t.Revision) != 64 || len(t.Machine) > 128 {
			return ErrInvalid
		}
		if t.Revision == m.Revision && ValidateTranslation(m.Source, t.Content) != nil {
			return ErrInvalid
		}
		if t.PublishedRevision != "" && (ValidateForms(t.Published) != nil || len(t.PublishedRevision) != 64) {
			return ErrInvalid
		}
	}
	if bytes > 16<<20 {
		return ErrLimit
	}
	return nil
}
