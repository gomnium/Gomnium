package locale

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/nicksnyder/go-i18n/v2/i18n"
	i18ntemplate "github.com/nicksnyder/go-i18n/v2/i18n/template"
	"golang.org/x/text/language"
)

// Snapshot is immutable after construction; all exported results are copies.
type Snapshot struct {
	version    uint64
	languages  map[string]Language
	messages   map[string]Message
	catalogs   map[string]map[string]Forms
	bundles    map[string]*i18n.Bundle
	defaultTag string
}

func (s *Snapshot) Version() uint64 { return s.version }

// NewSnapshot is pure: it neither loads a database nor starts a worker.
func NewSnapshot(state State) (*Snapshot, error) {
	if e := state.Validate(); e != nil {
		return nil, e
	}
	if len(state.Languages) == 0 {
		return nil, ErrInvalid
	}
	s := &Snapshot{version: state.Version, languages: map[string]Language{}, messages: map[string]Message{}, catalogs: map[string]map[string]Forms{}, bundles: map[string]*i18n.Bundle{}}
	for tag, l := range state.Languages {
		if !l.Enabled {
			continue
		}
		s.languages[tag] = l
		s.catalogs[tag] = map[string]Forms{}
		if l.Default {
			s.defaultTag = tag
		}
	}
	for key, m := range state.Messages {
		if m.Obsolete {
			continue
		}
		s.messages[key] = m
		if cat, ok := s.catalogs[m.SourceLanguage]; ok {
			cat[key] = m.Source
		}
	}
	for _, t := range state.Translations {
		m, ok := s.messages[t.Key]
		cat, enabled := s.catalogs[t.Language]
		if ok && enabled && t.PublishedRevision == m.Revision && ValidateTranslation(m.Source, t.Published) == nil {
			cat[t.Key] = t.Published
		}
	}
	for tag, cat := range s.catalogs {
		b := i18n.NewBundle(language.MustParse(tag))
		for key, f := range cat {
			if e := b.AddMessages(language.MustParse(tag), message(key, f)); e != nil {
				return nil, ErrInvalid
			}
		}
		s.bundles[tag] = b
	}
	return s, nil
}
func message(key string, f Forms) *i18n.Message {
	return &i18n.Message{ID: key, Zero: f.Zero, One: f.One, Two: f.Two, Few: f.Few, Many: f.Many, Other: f.Other}
}

func (s *Snapshot) resolve(tag string) (string, error) {
	tag, e := CanonicalTag(tag)
	if e != nil {
		return "", e
	}
	if _, ok := s.languages[tag]; ok {
		return tag, nil
	}
	t := language.MustParse(tag)
	for p := t.Parent(); p != language.Und; p = p.Parent() {
		if _, ok := s.languages[p.String()]; ok {
			return p.String(), nil
		}
	}
	tags := make([]language.Tag, 0, len(s.languages))
	base, _ := t.Base()
	for _, l := range s.Languages() {
		v := language.MustParse(l.Tag)
		b, _ := v.Base()
		if b == base {
			tags = append(tags, v)
		}
	}
	if len(tags) > 0 {
		_, i, _ := language.NewMatcher(tags).Match(t)
		return tags[i].String(), nil
	}
	return s.defaultTag, nil
}
func (s *Snapshot) chain(tag, key string) []string {
	out := []string{}
	seen := map[string]bool{}
	add := func(start string) {
		for start != "" && !seen[start] {
			seen[start] = true
			out = append(out, start)
			start = s.languages[start].Fallback
		}
	}
	add(tag)
	add(s.defaultTag)
	if m, ok := s.messages[key]; ok {
		if _, enabled := s.languages[m.SourceLanguage]; enabled {
			add(m.SourceLanguage)
		}
	}
	return out
}

// Translate returns the key and ErrNotFound for unknown keys. Invalid data,
// plural counts or missing placeholders return the key and a safe error, never
// partial template output. Count accepts an integer or decimal string for CLDR.
func (s *Snapshot) Translate(tag, key string, data Data, count any) (string, error) {
	if e := validateData(data); e != nil {
		return key, e
	}
	switch count.(type) {
	case nil, int, int8, int16, int32, int64:
	case uint, uint8, uint16, uint32, uint64:
		count = fmt.Sprint(count)
	case string:
		if len(count.(string)) > 64 {
			return key, ErrInvalid
		}
	default:
		return key, ErrInvalid
	}
	selected, e := s.resolve(tag)
	if e != nil {
		return key, e
	}
	if _, ok := s.messages[key]; !ok {
		return key, ErrNotFound
	}
	for _, lang := range s.chain(selected, key) {
		if _, ok := s.catalogs[lang][key]; !ok {
			continue
		}
		result, e := i18n.NewLocalizer(s.bundles[lang], lang).Localize(&i18n.LocalizeConfig{MessageID: key, TemplateData: map[string]any(data), PluralCount: count, TemplateParser: &i18ntemplate.TextParser{Option: "missingkey=error"}})
		if e != nil || len(result) > MaxText*4 {
			return key, ErrInvalid
		}
		return result, nil
	}
	return key, ErrNotFound
}
func (s *Snapshot) Languages() []Language {
	out := make([]Language, 0, len(s.languages))
	for _, l := range s.languages {
		out = append(out, l)
	}
	slices.SortFunc(out, func(a, b Language) int { return compare(a.Tag, b.Tag) })
	return out
}

// CatalogFormat identifies the framework-independent JSON contract, separately
// from the committed publication revision.
const CatalogFormat = "gomnium.locale.v1"

// Catalog contains only explicitly publishable keys and effective published/source
// CLDR forms. It has no administration metadata or UI framework instructions.
type Catalog struct {
	Format           string            `json:"format"`
	Version          uint64            `json:"version"`
	Language         string            `json:"language"`
	Languages        []Language        `json:"languages"`
	Messages         map[string]Forms  `json:"messages"`
	MessageLanguages map[string]string `json:"message_languages"`
}

func (s *Snapshot) Export(tag string) (Catalog, error) {
	selected, e := s.resolve(tag)
	if e != nil {
		return Catalog{}, e
	}
	c := Catalog{Format: CatalogFormat, Version: s.version, Language: selected, Languages: s.Languages(), Messages: map[string]Forms{}, MessageLanguages: map[string]string{}}
	for key, m := range s.messages {
		if !m.Public {
			continue
		}
		for _, lang := range s.chain(selected, key) {
			if f, ok := s.catalogs[lang][key]; ok {
				c.Messages[key] = f
				c.MessageLanguages[key] = lang
				break
			}
		}
	}
	return c, nil
}

// Translator atomically replaces complete snapshots. Refresh is explicit and
// serialized locally; failed loads keep the last valid snapshot. Instances see
// commits only after their own Refresh; there is no hidden polling or pub/sub.
type Translator struct {
	mu      sync.Mutex
	current atomic.Pointer[Snapshot]
}

func New(snapshot *Snapshot) (*Translator, error) {
	if snapshot == nil || snapshot.defaultTag == "" {
		return nil, ErrInvalid
	}
	t := &Translator{}
	t.current.Store(snapshot)
	return t, nil
}
func (t *Translator) Snapshot() *Snapshot { return t.current.Load() }
func (t *Translator) Refresh(ctx context.Context, store Store) error {
	if nilValue(store) {
		return ErrInvalid
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	state, e := store.Load(ctx)
	if e != nil {
		return e
	}
	next, e := NewSnapshot(state)
	if e != nil {
		return e
	}
	old := t.current.Load()
	if old != nil && next.version < old.version {
		return fmt.Errorf("%w: catalog version regressed", ErrStale)
	}
	t.current.Store(next)
	return nil
}
