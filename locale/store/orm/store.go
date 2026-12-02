// Package orm persists bounded Locale catalogs using generated Gomnium ORM
// facades. Native Ent supplies transactions and catalog row locks; no custom SQL
// persistence engine, pool, import-time I/O or automatic migration is used.
package orm

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"reflect"

	"github.com/gomnium/gomnium/locale"
	"github.com/gomnium/gomnium/locale/store/orm/models"
	"github.com/gomnium/gomnium/locale/store/orm/models/ent"
	"github.com/gomnium/gomnium/locale/store/orm/models/ent/catalogstate"
	query "github.com/gomnium/gomnium/orm"
)

type Options struct {
	DB      *sql.DB
	Dialect string
}
type Store struct{ client *models.Client }

var _ locale.Store = (*Store)(nil)

func New(o Options) (*Store, error) {
	if o.DB == nil || o.Dialect != "postgres" {
		return nil, locale.ErrInvalid
	}
	c, e := models.NewClient(o.DB, o.Dialect)
	if e != nil {
		return nil, locale.ErrInvalid
	}
	return &Store{c}, nil
}
func safe(e error) error {
	if e == nil {
		return nil
	}
	for _, v := range []error{locale.ErrInvalid, locale.ErrConflict, locale.ErrNotFound, locale.ErrDenied, locale.ErrLimit, locale.ErrStale, context.Canceled, context.DeadlineExceeded} {
		if errors.Is(e, v) {
			return v
		}
	}
	if ent.IsConstraintError(e) {
		return locale.ErrConflict
	}
	return locale.ErrUnavailable
}
func (s *Store) transaction(ctx context.Context, write bool, fn func(*models.Client, uint64) error) error {
	if s == nil || s.client == nil {
		return locale.ErrInvalid
	}
	tx, e := s.client.Begin(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if e != nil {
		return safe(e)
	}
	defer func() { _ = tx.Rollback() }()
	lock := tx.CatalogState.Query().Where(catalogstate.IDEQ(1))
	if write {
		lock.ForUpdate()
	} else {
		lock.ForShare()
	}
	row, e := lock.Only(ctx)
	if e != nil {
		return safe(e)
	}
	if row.Version < 0 {
		return locale.ErrInvalid
	}
	if e = fn(tx.Client(), uint64(row.Version)); e != nil {
		return errors.Join(safe(e), safe(tx.Rollback()))
	}
	return safe(tx.Commit())
}
func (s *Store) Load(ctx context.Context) (locale.State, error) {
	var state locale.State
	e := s.transaction(ctx, false, func(c *models.Client, version uint64) error { var e error; state, e = load(ctx, c, version); return e })
	if e != nil {
		return locale.State{}, e
	}
	return state, nil
}

// Update serializes writers across instances. It performs bounded administrative
// aggregate reads and persists only differences. Public lookups use snapshots.
// Removed records are rejected; history is append-only.
func (s *Store) Update(ctx context.Context, fn func(*locale.State) error) error {
	if fn == nil {
		return locale.ErrInvalid
	}
	return s.transaction(ctx, true, func(c *models.Client, version uint64) error {
		before, e := load(ctx, c, version)
		if e != nil {
			return e
		}
		after := before.Clone()
		if e = fn(&after); e != nil {
			return e
		}
		if e = after.Validate(); e != nil {
			return e
		}
		if after.Version != before.Version {
			return locale.ErrInvalid
		}
		if reflect.DeepEqual(before, after) {
			return nil
		}
		if version >= math.MaxInt64 {
			return locale.ErrLimit
		}
		if e = save(ctx, c, before, after); e != nil {
			return e
		}
		row := models.CatalogState{ID: 1, Version: int64(version + 1)}
		return row.Update(ctx, c, "Version")
	})
}
func load(ctx context.Context, c *models.Client, version uint64) (locale.State, error) {
	state := locale.EmptyState()
	state.Version = version
	languages, e := c.QueryLanguage().Limit(locale.MaxLanguages + 1).All(ctx)
	if e != nil {
		return state, e
	}
	if len(languages) > locale.MaxLanguages {
		return state, locale.ErrLimit
	}
	tags := map[int]string{}
	for _, l := range languages {
		tags[l.ID] = l.Tag
	}
	for _, l := range languages {
		fallback := ""
		if l.FallbackID != nil {
			var ok bool
			fallback, ok = tags[*l.FallbackID]
			if !ok {
				return state, locale.ErrInvalid
			}
		}
		state.Languages[l.Tag] = locale.Language{Tag: l.Tag, Name: l.Name, Enabled: l.Enabled, Default: l.IsDefault, Fallback: fallback}
	}
	messages, e := c.QueryMessage().Limit(locale.MaxMessages + 1).All(ctx)
	if e != nil {
		return state, e
	}
	if len(messages) > locale.MaxMessages {
		return state, locale.ErrLimit
	}
	keys := map[int]string{}
	for _, m := range messages {
		var d locale.Descriptor
		if len(m.Definition) > 65536 || json.Unmarshal([]byte(m.Definition), &d) != nil || d.Key != m.Key || tags[m.SourceLanguageID] != d.SourceLanguage {
			return state, locale.ErrInvalid
		}
		state.Messages[m.Key] = locale.Message{Descriptor: d, Revision: m.Revision, Obsolete: m.Obsolete}
		keys[m.ID] = m.Key
	}
	translations, e := c.QueryTranslation().Limit(locale.MaxTranslations + 1).All(ctx)
	if e != nil {
		return state, e
	}
	if len(translations) > locale.MaxTranslations {
		return state, locale.ErrLimit
	}
	for _, row := range translations {
		var t locale.Translation
		if len(row.Payload) > 131072 || json.Unmarshal([]byte(row.Payload), &t) != nil || keys[row.MessageID] != t.Key || tags[row.LanguageID] != t.Language || row.Status != string(t.Status) || row.SourceRevision != t.Revision || !row.UpdatedAt.Equal(t.UpdatedAt) {
			return state, locale.ErrInvalid
		}
		state.Translations[locale.Pair{Key: t.Key, Language: t.Language}] = t
	}
	return state, state.Validate()
}

func encode(v any) string { b, _ := json.Marshal(v); return string(b) }
func save(ctx context.Context, c *models.Client, before, after locale.State) error {
	// No administrative API deletes messages, languages, translations or history.
	for k := range before.Languages {
		if _, ok := after.Languages[k]; !ok {
			return locale.ErrInvalid
		}
	}
	for k := range before.Messages {
		if _, ok := after.Messages[k]; !ok {
			return locale.ErrInvalid
		}
	}
	for k := range before.Translations {
		if _, ok := after.Translations[k]; !ok {
			return locale.ErrInvalid
		}
	}
	languageIDs := map[string]int{}
	// Clear the old unique default before assigning a new one, within this Tx.
	for tag, l := range before.Languages {
		row, e := c.QueryLanguage().Where(query.Eq("Tag", tag)).First(ctx)
		if e != nil {
			return e
		}
		languageIDs[tag] = row.ID
		if l.Default && !after.Languages[tag].Default {
			row.IsDefault = false
			if e = row.Update(ctx, c); e != nil {
				return e
			}
		}
	}
	for tag, l := range after.Languages {
		if _, ok := before.Languages[tag]; !ok {
			row := models.Language{Tag: tag, Name: l.Name, Enabled: l.Enabled, IsDefault: false}
			if e := row.Create(ctx, c); e != nil {
				return e
			}
			languageIDs[tag] = row.ID
		}
	}
	for tag, l := range after.Languages {
		if old, ok := before.Languages[tag]; ok && old == l {
			continue
		}
		row := models.Language{ID: languageIDs[tag], Name: l.Name, Enabled: l.Enabled, IsDefault: l.Default}
		if l.Fallback != "" {
			id := languageIDs[l.Fallback]
			row.FallbackID = &id
		}
		if e := row.Update(ctx, c, "Name", "Enabled", "IsDefault", "FallbackID"); e != nil {
			return e
		}
	}
	messageIDs := map[string]int{}
	for key, m := range after.Messages {
		if old, ok := before.Messages[key]; ok {
			row, e := c.QueryMessage().Where(query.Eq("Key", key)).First(ctx)
			if e != nil {
				return e
			}
			messageIDs[key] = row.ID
			if old == m {
				continue
			}
			row.SourceLanguageID = languageIDs[m.SourceLanguage]
			row.Definition = encode(m.Descriptor)
			row.Revision = m.Revision
			row.Obsolete = m.Obsolete
			if e = row.Update(ctx, c); e != nil {
				return e
			}
		} else {
			row := models.Message{Key: key, SourceLanguageID: languageIDs[m.SourceLanguage], Definition: encode(m.Descriptor), Revision: m.Revision, Obsolete: m.Obsolete}
			if e := row.Create(ctx, c); e != nil {
				return e
			}
			messageIDs[key] = row.ID
		}
	}
	translationIDs := map[locale.Pair]int{}
	for pair, t := range after.Translations {
		row := models.Translation{MessageID: messageIDs[pair.Key], LanguageID: languageIDs[pair.Language], Payload: encode(t), Status: string(t.Status), SourceRevision: t.Revision, UpdatedAt: t.UpdatedAt}
		if old, ok := before.Translations[pair]; ok {
			existing, e := c.QueryTranslation().Where(query.Eq("MessageID", row.MessageID), query.Eq("LanguageID", row.LanguageID)).First(ctx)
			if e != nil {
				return e
			}
			translationIDs[pair] = existing.ID
			if old == t {
				continue
			}
			row.ID = existing.ID
			if e = row.Update(ctx, c, "Payload", "Status", "SourceRevision", "UpdatedAt"); e != nil {
				return e
			}
		} else {
			if e := row.Create(ctx, c); e != nil {
				return e
			}
			translationIDs[pair] = row.ID
		}
	}
	for _, change := range after.Changes {
		id, ok := translationIDs[locale.Pair{Key: change.Translation.Key, Language: change.Translation.Language}]
		if !ok || len(change.Actor) == 0 || len(change.Actor) > 256 {
			return locale.ErrInvalid
		}
		history := models.TranslationRevision{TranslationID: id, Payload: encode(change.Translation), Action: change.Action, Actor: change.Actor, ModifiedAt: change.At}
		if e := history.Create(ctx, c); e != nil {
			return e
		}
	}
	return nil
}
