package locale

import (
	"context"
	"reflect"
	"slices"
	"sync/atomic"
	"time"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/rbac"
)

// Permissions are exact application-selected RBAC keys. All must be distinct;
// nothing creates roles, grants or implicit administrators.
type Permissions struct{ Read, Languages, Sync, Edit, Review, Publish, Machine string }
type Options struct {
	Store       Store
	Authorizer  *rbac.Authorizer
	Permissions Permissions
}
type Service struct {
	store       Store
	authorizer  *rbac.Authorizer
	permissions Permissions
	machineBusy atomic.Bool
}

func nilValue(v any) bool {
	if v == nil {
		return true
	}
	r := reflect.ValueOf(v)
	switch r.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Func, reflect.Map, reflect.Slice, reflect.Chan:
		return r.IsNil()
	}
	return false
}
func NewService(o Options) (*Service, error) {
	if nilValue(o.Store) || o.Authorizer == nil {
		return nil, ErrInvalid
	}
	seen := map[string]bool{}
	for _, p := range []string{o.Permissions.Read, o.Permissions.Languages, o.Permissions.Sync, o.Permissions.Edit, o.Permissions.Review, o.Permissions.Publish, o.Permissions.Machine} {
		if rbac.ValidatePermission(p) != nil || seen[p] {
			return nil, ErrInvalid
		}
		seen[p] = true
	}
	return &Service{store: o.Store, authorizer: o.Authorizer, permissions: o.Permissions}, nil
}
func (s *Service) allow(ctx context.Context, p auth.Principal, key string) error {
	ok, e := s.authorizer.Check(ctx, p, key)
	if e != nil {
		return e
	}
	if !ok {
		return ErrDenied
	}
	return nil
}
func (s *Service) mutate(ctx context.Context, p auth.Principal, key string, fn func(*State) error) error {
	if e := s.allow(ctx, p, key); e != nil {
		return e
	}
	return s.store.Update(ctx, func(state *State) error {
		if e := fn(state); e != nil {
			return e
		}
		return state.Validate()
	})
}
func (s *Service) Languages(ctx context.Context, p auth.Principal) ([]Language, error) {
	if e := s.allow(ctx, p, s.permissions.Read); e != nil {
		return nil, e
	}
	state, e := s.store.Load(ctx)
	if e != nil {
		return nil, e
	}
	out := make([]Language, 0, len(state.Languages))
	for _, l := range state.Languages {
		out = append(out, l)
	}
	slices.SortFunc(out, func(a, b Language) int { return compare(a.Tag, b.Tag) })
	return out, nil
}

// PublicationSnapshot loads one committed catalog after checking the explicit
// Publish permission. Filesystem publication is a separate application-owned
// action; this method performs no writes and installs no translator default.
func (s *Service) PublicationSnapshot(ctx context.Context, p auth.Principal) (*Snapshot, error) {
	if err := s.allow(ctx, p, s.permissions.Publish); err != nil {
		return nil, err
	}
	state, err := s.store.Load(ctx)
	if err != nil {
		return nil, err
	}
	return NewSnapshot(state)
}

// SetLanguage adds or updates a language. Selecting a new default explicitly
// clears the prior default atomically; disabling a required fallback is rejected.
func (s *Service) SetLanguage(ctx context.Context, p auth.Principal, l Language) error {
	tag, e := CanonicalTag(l.Tag)
	if e != nil {
		return e
	}
	l.Tag = tag
	if l.Fallback != "" {
		l.Fallback, e = CanonicalTag(l.Fallback)
		if e != nil {
			return e
		}
	}
	return s.mutate(ctx, p, s.permissions.Languages, func(state *State) error {
		if l.Default {
			for tag, old := range state.Languages {
				old.Default = false
				state.Languages[tag] = old
			}
		}
		state.Languages[l.Tag] = l
		return nil
	})
}

type SyncReport struct {
	Added, Changed, Obsolete, Restored []string
	Missing                            []Pair
}

// Sync reconciles a COMPLETE application metadata snapshot. Missing keys are
// tombstoned, never deleted. Renames deliberately add a key and obsolete the old.
func (s *Service) Sync(ctx context.Context, p auth.Principal, metadata *Metadata) (SyncReport, error) {
	var report SyncReport
	if metadata == nil {
		return report, ErrInvalid
	}
	descriptors := metadata.Descriptors()
	e := s.mutate(ctx, p, s.permissions.Sync, func(state *State) error {
		active := map[string]bool{}
		for _, d := range descriptors {
			active[d.Key] = true
			old, exists := state.Messages[d.Key]
			if exists && (old.Origin != d.Origin || old.Owner != d.Owner) {
				return ErrConflict
			}
			if !exists {
				report.Added = append(report.Added, d.Key)
			} else if old.Revision != d.Revision() || old.Descriptor != d {
				report.Changed = append(report.Changed, d.Key)
			}
			if exists && old.Obsolete {
				report.Restored = append(report.Restored, d.Key)
			}
			state.Messages[d.Key] = Message{Descriptor: d, Revision: d.Revision()}
		}
		for key, m := range state.Messages {
			if !active[key] {
				if !m.Obsolete {
					report.Obsolete = append(report.Obsolete, key)
				}
				m.Obsolete = true
				state.Messages[key] = m
			}
		}
		report.Missing = missing(*state)
		slices.Sort(report.Obsolete)
		return nil
	})
	if e != nil {
		return SyncReport{}, e
	}
	return report, nil
}
func missing(state State) []Pair {
	out := []Pair{}
	for key, m := range state.Messages {
		if m.Obsolete {
			continue
		}
		for tag, l := range state.Languages {
			if !l.Enabled || tag == m.SourceLanguage {
				continue
			}
			t, ok := state.Translations[Pair{key, tag}]
			if !ok || t.PublishedRevision != m.Revision {
				out = append(out, Pair{key, tag})
			}
		}
	}
	slices.SortFunc(out, func(a, b Pair) int {
		if a.Key == b.Key {
			return compare(a.Language, b.Language)
		}
		return compare(a.Key, b.Key)
	})
	return out
}

type Filter struct {
	Origin                      Origin
	Owner, Language             string
	Status                      Status
	Missing, Outdated, Obsolete bool
	Offset, Limit               int
}
type Entry struct {
	Version           uint64
	Message           Message
	Translation       *Translation
	Missing, Outdated bool
}

// List is bounded administrative inspection. Missing means no CURRENT published
// translation for the selected language; outdated compares the working revision.
func (s *Service) List(ctx context.Context, p auth.Principal, f Filter) ([]Entry, error) {
	if e := s.allow(ctx, p, s.permissions.Read); e != nil {
		return nil, e
	}
	if f.Limit < 1 || f.Limit > 1000 || f.Offset < 0 || f.Offset > MaxMessages {
		return nil, ErrInvalid
	}
	state, e := s.store.Load(ctx)
	if e != nil {
		return nil, e
	}
	if f.Language != "" {
		if _, ok := state.Languages[f.Language]; !ok {
			return nil, ErrNotFound
		}
	} else if f.Missing || f.Outdated || f.Status != "" {
		return nil, ErrInvalid
	}
	keys := make([]string, 0, len(state.Messages))
	for k := range state.Messages {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := []Entry{}
	skip := 0
	for _, key := range keys {
		m := state.Messages[key]
		if m.Obsolete != f.Obsolete || f.Origin != "" && m.Origin != f.Origin || f.Owner != "" && m.Owner != f.Owner {
			continue
		}
		entry := Entry{Version: state.Version, Message: m}
		t, ok := state.Translations[Pair{key, f.Language}]
		entry.Missing = f.Language != "" && f.Language != m.SourceLanguage && (!ok || t.PublishedRevision != m.Revision)
		if ok {
			copy := t
			entry.Translation = &copy
			entry.Outdated = t.Revision != m.Revision
		}
		if f.Missing && !entry.Missing || f.Outdated && !entry.Outdated || f.Status != "" && (!ok || t.Status != f.Status) {
			continue
		}
		if skip < f.Offset {
			skip++
			continue
		}
		out = append(out, entry)
		if len(out) == f.Limit {
			break
		}
	}
	return out, nil
}
func record(state *State, p auth.Principal, t Translation, action string) {
	state.Translations[Pair{t.Key, t.Language}] = t
	state.Changes = append(state.Changes, Change{Translation: t, Action: action, Actor: p.User().ID, At: t.UpdatedAt})
}

// Edit uses optimistic catalog versioning, preserves approved content, and always
// resets working status to draft. Revision must match the current source.
func (s *Service) Edit(ctx context.Context, p auth.Principal, version uint64, key, lang, revision string, forms Forms) error {
	return s.mutate(ctx, p, s.permissions.Edit, func(state *State) error {
		if version != state.Version {
			return ErrStale
		}
		m, ok := state.Messages[key]
		if !ok || m.Obsolete {
			return ErrNotFound
		}
		if revision != m.Revision {
			return ErrStale
		}
		if _, ok := state.Languages[lang]; !ok || lang == m.SourceLanguage {
			return ErrInvalid
		}
		if e := ValidateTranslation(m.Source, forms); e != nil {
			return e
		}
		t := state.Translations[Pair{key, lang}]
		t.Key = key
		t.Language = lang
		t.Content = forms
		t.Status = Draft
		t.Revision = revision
		t.Machine = ""
		t.UpdatedAt = time.Now().UTC().Truncate(time.Microsecond)
		record(state, p, t, "edit")
		return nil
	})
}

// Transition requires distinct review/publish grants. Publication requires an
// already-reviewed working version; edits cannot retain prior approval.
func (s *Service) Transition(ctx context.Context, p auth.Principal, version uint64, key, lang string, status Status) error {
	permission := s.permissions.Review
	if status == Published {
		permission = s.permissions.Publish
	} else if status != Reviewed {
		return ErrInvalid
	}
	return s.mutate(ctx, p, permission, func(state *State) error {
		if version != state.Version {
			return ErrStale
		}
		m, ok := state.Messages[key]
		if !ok || m.Obsolete {
			return ErrNotFound
		}
		t, ok := state.Translations[Pair{key, lang}]
		if !ok {
			return ErrNotFound
		}
		if t.Revision != m.Revision {
			return ErrStale
		}
		if status == Reviewed && t.Status != Draft || status == Published && t.Status != Reviewed {
			return ErrConflict
		}
		if e := ValidateTranslation(m.Source, t.Content); e != nil {
			return e
		}
		t.Status = status
		t.UpdatedAt = time.Now().UTC().Truncate(time.Microsecond)
		if status == Published {
			t.Published = t.Content
			t.PublishedRevision = t.Revision
		}
		record(state, p, t, string(status))
		return nil
	})
}
