package orm

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gomnium/gomnium/locale"
	"github.com/gomnium/gomnium/locale/store/orm/models"
	native "github.com/gomnium/gomnium/locale/store/orm/models/ent"
)

func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func want(t *testing.T, e, target error) {
	t.Helper()
	if !errors.Is(e, target) {
		t.Fatalf("got %v want %v", e, target)
	}
}
func fixture(t *testing.T) (*Store, sqlmock.Sqlmock) {
	t.Helper()
	db, m, e := sqlmock.New()
	must(t, e)
	s, e := New(Options{db, "postgres"})
	must(t, e)
	t.Cleanup(func() {
		if e := m.ExpectationsWereMet(); e != nil {
			t.Error(e)
		}
		_ = db.Close()
	})
	return s, m
}

type step struct {
	pattern string
	columns []string
	values  [][]driver.Value
	exec    bool
}

func rows(pattern string, columns []string, values ...[]driver.Value) step {
	return step{pattern: pattern, columns: columns, values: values}
}
func execute(pattern string) step { return step{pattern: pattern, exec: true} }
func script(m sqlmock.Sqlmock, steps []step, fail int) {
	for i, s := range steps {
		if s.exec {
			e := m.ExpectExec(s.pattern)
			if i == fail {
				e.WillReturnError(errors.New("private SQL details"))
				return
			}
			e.WillReturnResult(sqlmock.NewResult(1, 1))
		} else {
			e := m.ExpectQuery(s.pattern)
			if i == fail {
				e.WillReturnError(errors.New("private SQL details"))
				return
			}
			r := sqlmock.NewRows(s.columns)
			for _, v := range s.values {
				r.AddRow(v...)
			}
			e.WillReturnRows(r)
		}
	}
}
func languageRows(values ...[]driver.Value) step {
	return rows(`SELECT.*gomnium_locale_languages`, []string{"id", "tag", "name", "enabled", "is_default", "fallback_id"}, values...)
}
func english() []driver.Value { return []driver.Value{int64(1), "en", "English", true, true, nil} }
func messageRows(values ...[]driver.Value) step {
	return rows(`SELECT.*gomnium_locale_messages`, []string{"id", "key", "source_language_id", "definition", "revision", "obsolete"}, values...)
}
func translationRows(values ...[]driver.Value) step {
	return rows(`SELECT.*gomnium_locale_translations`, []string{"id", "message_id", "language_id", "payload", "status", "source_revision", "updated_at"}, values...)
}
func sample() locale.State {
	s := locale.EmptyState()
	s.Version = 4
	s.Languages["en"] = locale.Language{Tag: "en", Name: "English", Enabled: true, Default: true}
	d := locale.Descriptor{Key: "common.save", SourceLanguage: "en", Source: locale.Forms{Other: "Save"}, Origin: locale.Application, Owner: "common", Public: true}
	s.Messages[d.Key] = locale.Message{Descriptor: d, Revision: d.Revision()}
	t := locale.Translation{Key: d.Key, Language: "en", Content: locale.Forms{Other: "Save"}, Status: locale.Draft, Revision: d.Revision(), UpdatedAt: time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)}
	s.Translations[locale.Pair{Key: d.Key, Language: "en"}] = t
	return s
}
func messageValue(s locale.State) []driver.Value {
	m := s.Messages["common.save"]
	return []driver.Value{int64(2), m.Key, int64(1), encode(m.Descriptor), m.Revision, m.Obsolete}
}
func translationValue(s locale.State) []driver.Value {
	t := s.Translations[locale.Pair{Key: "common.save", Language: "en"}]
	return []driver.Value{int64(3), int64(2), int64(1), encode(t), string(t.Status), t.Revision, t.UpdatedAt}
}
func loadSteps(s locale.State) []step {
	ls := languageRows()
	if len(s.Languages) > 0 {
		ls = languageRows(english())
	}
	ms := messageRows()
	if len(s.Messages) > 0 {
		ms = messageRows(messageValue(s))
	}
	ts := translationRows()
	if len(s.Translations) > 0 {
		ts = translationRows(translationValue(s))
	}
	return []step{ls, ms, ts}
}
func lock(write bool, version int64) step {
	suffix := "FOR SHARE"
	if write {
		suffix = "FOR UPDATE"
	}
	return rows(`SELECT.*gomnium_locale_state.*`+suffix, []string{"id", "version"}, []driver.Value{int64(1), version})
}

func TestSnapshotReadsAndTransactionFailures(t *testing.T) {
	state := sample()
	steps := append([]step{lock(false, 4)}, loadSteps(state)...)
	for fail := -1; fail < len(steps); fail++ {
		t.Run(fmt.Sprint(fail), func(t *testing.T) {
			s, m := fixture(t)
			m.ExpectBegin()
			script(m, steps, fail)
			if fail < 0 {
				m.ExpectCommit()
			} else {
				m.ExpectRollback()
			}
			got, e := s.Load(t.Context())
			if fail < 0 {
				must(t, e)
				if got.Version != 4 || got.Messages["common.save"].Revision != state.Messages["common.save"].Revision {
					t.Fatal(got)
				}
			} else {
				want(t, e, locale.ErrUnavailable)
			}
		})
	}
	s, m := fixture(t)
	m.ExpectBegin().WillReturnError(errors.New("private"))
	_, e := s.Load(t.Context())
	want(t, e, locale.ErrUnavailable)
	m.ExpectBegin()
	script(m, steps, -1)
	m.ExpectCommit().WillReturnError(errors.New("private"))
	_, e = s.Load(t.Context())
	want(t, e, locale.ErrUnavailable)
	m.ExpectBegin()
	script(m, []step{lock(false, -1)}, -1)
	m.ExpectRollback()
	_, e = s.Load(t.Context())
	want(t, e, locale.ErrInvalid)
	var nilStore *Store
	_, e = nilStore.Load(t.Context())
	want(t, e, locale.ErrInvalid)
	_, e = New(Options{})
	want(t, e, locale.ErrInvalid)
	_, e = New(Options{Dialect: "sqlite"})
	want(t, e, locale.ErrInvalid)
	for _, target := range []error{locale.ErrInvalid, locale.ErrConflict, locale.ErrNotFound, locale.ErrDenied, locale.ErrLimit, locale.ErrStale, context.Canceled, context.DeadlineExceeded} {
		want(t, safe(errors.Join(errors.New("private"), target)), target)
	}
	want(t, safe(&native.ConstraintError{}), locale.ErrConflict)
}
func TestUpdateNoopValidationAndCommit(t *testing.T) {
	for _, tc := range []struct {
		name    string
		fn      func(*locale.State) error
		err     error
		version int64
	}{
		{"noop", func(*locale.State) error { return nil }, nil, 4},
		{"callback", func(*locale.State) error { return locale.ErrDenied }, locale.ErrDenied, 4},
		{"invalid", func(s *locale.State) error { s.Languages["en"] = locale.Language{}; return nil }, locale.ErrInvalid, 4},
		{"version", func(s *locale.State) error { s.Version++; return nil }, locale.ErrInvalid, 4},
		{"overflow", func(s *locale.State) error {
			v := s.Messages["common.save"]
			v.Obsolete = true
			s.Messages[v.Key] = v
			return nil
		}, locale.ErrLimit, math.MaxInt64},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, m := fixture(t)
			m.ExpectBegin()
			steps := append([]step{lock(true, tc.version)}, loadSteps(sample())...)
			script(m, steps, -1)
			if tc.err == nil {
				m.ExpectCommit()
			} else {
				m.ExpectRollback()
			}
			e := s.Update(t.Context(), tc.fn)
			if tc.err != nil {
				want(t, e, tc.err)
			} else {
				must(t, e)
			}
		})
	}
	s, m := fixture(t)
	want(t, s.Update(t.Context(), nil), locale.ErrInvalid)
	m.ExpectBegin()
	script(m, append([]step{lock(true, 4)}, loadSteps(sample())...), 1)
	m.ExpectRollback()
	want(t, s.Update(t.Context(), func(*locale.State) error { return nil }), locale.ErrUnavailable)
	// A source tombstone is persisted, followed by the version update in one Tx.
	steps := append([]step{lock(true, 4)}, loadSteps(sample())...)
	steps = append(steps, languageRows(english()), messageRows(messageValue(sample())), execute(`UPDATE "public"."gomnium_locale_messages"`), messageRows(messageValue(sample())), translationRows(translationValue(sample())), execute(`UPDATE "public"."gomnium_locale_state"`), rows(`SELECT.*gomnium_locale_state`, []string{"id", "version"}, []driver.Value{int64(1), int64(5)}))
	for fail := -1; fail < len(steps); fail++ {
		t.Run(fmt.Sprintf("commit/%d", fail), func(t *testing.T) {
			s, m := fixture(t)
			m.ExpectBegin()
			script(m, steps, fail)
			if fail < 0 {
				m.ExpectCommit()
			} else {
				m.ExpectRollback()
			}
			e := s.Update(t.Context(), func(state *locale.State) error {
				v := state.Messages["common.save"]
				v.Obsolete = true
				state.Messages[v.Key] = v
				return nil
			})
			if fail < 0 {
				must(t, e)
			} else {
				want(t, e, locale.ErrUnavailable)
			}
		})
	}
}
func TestGeneratedFacadePersistenceAndRollbackBoundaries(t *testing.T) {
	after := sample()
	tr := after.Translations[locale.Pair{Key: "common.save", Language: "en"}]
	after.Changes = []locale.Change{{Translation: tr, Action: "edit", Actor: "operator", At: tr.UpdatedAt}}
	// A single-language fixture keeps statement ordering deterministic. Multiple
	// language/FK/default behavior is covered by real PostgreSQL integration.
	create := []step{rows(`INSERT INTO "public"."gomnium_locale_languages"`, []string{"id"}, []driver.Value{int64(1)}), execute(`UPDATE "public"."gomnium_locale_languages"`), languageRows(english()), rows(`INSERT INTO "public"."gomnium_locale_messages"`, []string{"id"}, []driver.Value{int64(2)}), rows(`INSERT INTO "public"."gomnium_locale_translations"`, []string{"id"}, []driver.Value{int64(3)}), rows(`INSERT INTO "public"."gomnium_locale_history"`, []string{"id"}, []driver.Value{int64(4)})}
	update := []step{languageRows(english()), execute(`UPDATE "public"."gomnium_locale_languages"`), languageRows(english()), execute(`UPDATE "public"."gomnium_locale_languages"`), languageRows(english()), messageRows(messageValue(sample())), execute(`UPDATE "public"."gomnium_locale_messages"`), messageRows(messageValue(sample())), translationRows(translationValue(sample())), execute(`UPDATE "public"."gomnium_locale_translations"`), translationRows(translationValue(sample())), rows(`INSERT INTO "public"."gomnium_locale_history"`, []string{"id"}, []driver.Value{int64(4)})}
	modified := after.Clone()
	l := modified.Languages["en"]
	l.Default = false
	l.Name = "Changed"
	l.Fallback = "en"
	modified.Languages["en"] = l
	msg := modified.Messages["common.save"]
	msg.Obsolete = true
	modified.Messages[msg.Key] = msg
	tr.Content.Other = "Changed"
	modified.Translations[locale.Pair{Key: tr.Key, Language: tr.Language}] = tr
	for _, tc := range []struct {
		name          string
		before, after locale.State
		steps         []step
	}{{"create", locale.EmptyState(), after, create}, {"update", sample(), modified, update}} {
		for fail := -1; fail < len(tc.steps); fail++ {
			t.Run(fmt.Sprintf("%s/%d", tc.name, fail), func(t *testing.T) {
				s, m := fixture(t)
				m.ExpectBegin()
				script(m, tc.steps, fail)
				m.ExpectRollback()
				e := s.client.WithTx(t.Context(), nil, func(c *models.Client) error {
					if e := save(t.Context(), c, tc.before, tc.after); e != nil {
						return e
					}
					return locale.ErrDenied
				})
				if fail < 0 {
					want(t, e, locale.ErrDenied)
				} else if !strings.Contains(e.Error(), "private SQL details") {
					t.Fatal(e)
				}
			})
		}
	}
	// Removal and bad history cannot become destructive writes.
	for _, change := range []func(*locale.State){func(s *locale.State) { delete(s.Languages, "en") }, func(s *locale.State) { delete(s.Messages, "common.save") }, func(s *locale.State) { delete(s.Translations, locale.Pair{Key: "common.save", Language: "en"}) }} {
		s, _ := fixture(t)
		invalid := sample()
		change(&invalid)
		want(t, save(t.Context(), s.client, sample(), invalid), locale.ErrInvalid)
	}
	s, m := fixture(t)
	invalid := sample()
	invalid.Changes = []locale.Change{{Translation: tr}}
	script(m, []step{languageRows(english()), messageRows(messageValue(sample())), translationRows(translationValue(sample()))}, -1)
	want(t, save(t.Context(), s.client, sample(), invalid), locale.ErrInvalid)
}
func TestCorruptAndOversizedCatalogsFailClosed(t *testing.T) {
	cases := []struct {
		name  string
		steps []step
		err   error
	}{
		{"fallback", []step{languageRows([]driver.Value{int64(1), "en", "English", true, true, int64(99)})}, locale.ErrInvalid},
		{"definition", []step{languageRows(english()), messageRows([]driver.Value{int64(2), "common.save", int64(1), "invalid", strings.Repeat("a", 64), false})}, locale.ErrInvalid},
		{"translation", []step{languageRows(english()), messageRows(messageValue(sample())), translationRows([]driver.Value{int64(3), int64(2), int64(1), "invalid", "draft", strings.Repeat("a", 64), time.Now()})}, locale.ErrInvalid},
	}
	manyLanguages := languageRows()
	for i := range locale.MaxLanguages + 1 {
		manyLanguages.values = append(manyLanguages.values, []driver.Value{int64(i + 1), "en", "English", true, true, nil})
	}
	cases = append(cases, struct {
		name  string
		steps []step
		err   error
	}{"languages limit", []step{manyLanguages}, locale.ErrLimit})
	manyMessages := messageRows()
	for range locale.MaxMessages + 1 {
		manyMessages.values = append(manyMessages.values, messageValue(sample()))
	}
	cases = append(cases, struct {
		name  string
		steps []step
		err   error
	}{"message limit", []step{languageRows(english()), manyMessages}, locale.ErrLimit})
	manyTranslations := translationRows()
	v := translationValue(sample())
	for range locale.MaxTranslations + 1 {
		manyTranslations.values = append(manyTranslations.values, v)
	}
	cases = append(cases, struct {
		name  string
		steps []step
		err   error
	}{"translation limit", []step{languageRows(english()), messageRows(messageValue(sample())), manyTranslations}, locale.ErrLimit})
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, m := fixture(t)
			script(m, tc.steps, -1)
			_, e := load(t.Context(), s.client, 0)
			want(t, e, tc.err)
		})
	}
	// Successful fallback and detached language IDs are checked through the facade.
	s, m := fixture(t)
	script(m, []step{languageRows(english(), []driver.Value{int64(2), "de", "Deutsch", true, false, int64(1)}), messageRows(), translationRows()}, -1)
	state, e := load(t.Context(), s.client, 3)
	must(t, e)
	if state.Languages["de"].Fallback != "en" {
		t.Fatal(state)
	}
}
