package orm

import (
	"context"
	"math"

	"github.com/gomnium/gomnium/locale"
	"github.com/gomnium/gomnium/locale/store/orm/models"
	"github.com/gomnium/gomnium/locale/store/orm/models/ent/language"
	"github.com/gomnium/gomnium/locale/store/orm/models/ent/translation"
	"github.com/gomnium/gomnium/locale/store/orm/models/ent/translationrevision"
)

// RemoveLanguage serializes deletion with edits and catalog publication snapshots.
func (s *Store) RemoveLanguage(ctx context.Context, tag string, expected uint64) error {
	return s.transaction(ctx, true, func(c *models.Client, version uint64) error {
		if version != expected {
			return locale.ErrStale
		}
		if version >= math.MaxInt64 {
			return locale.ErrLimit
		}
		row, err := c.Language.Query().Where(language.TagEQ(tag)).Only(ctx)
		if err != nil {
			return err
		}
		if row.IsDefault {
			return locale.ErrConflict
		}
		owns := translation.LanguageIDEQ(row.ID)
		if _, err = c.TranslationRevision.Delete().Where(translationrevision.HasTranslationWith(owns)).Exec(ctx); err != nil {
			return err
		}
		if _, err = c.Translation.Delete().Where(owns).Exec(ctx); err != nil {
			return err
		}
		// Foreign keys protect source languages and languages used as fallbacks.
		if err = c.Language.DeleteOneID(row.ID).Exec(ctx); err != nil {
			return err
		}
		counter := models.CatalogState{ID: 1, Version: int64(version + 1)}
		return counter.Update(ctx, c, "Version")
	})
}
