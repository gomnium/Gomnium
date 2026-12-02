// Package orm provides model state and query vocabulary for generated Ent facades.
// Application structs are authoritative; generate supplies typed persistence code.
package orm

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
)

var (
	ErrConfiguration = errors.New("orm: invalid client configuration")
	ErrNotFound      = errors.New("orm: record not found")
	ErrField         = errors.New("orm: invalid field or condition")
	ErrUnloaded      = errors.New("orm: update requires loaded state or explicit fields")
	ErrImmutable     = errors.New("orm: immutable field")
	ErrPrimaryKey    = errors.New("orm: invalid or changed primary key")
	ErrRelation      = errors.New("orm: use explicit relation mutation")
)

// Model holds original scalar values. Generated code supplies detached snapshots.
// Models are request-owned mutable values; do not mutate one concurrently.
// Copying a model is safe: snapshots are immutable and replaced, never modified.
type Model struct {
	original  map[string]any
	relations []string
}

// Loaded reports whether a scalar or relation was loaded, including a loaded nil.
func (m Model) Loaded(field string) bool {
	_, ok := m.original[field]
	return ok || slices.Contains(m.relations, field)
}

// Snapshot is a generation integration point. Values must be detached from the model.
func (m *Model) Snapshot(values map[string]any, relations []string) {
	m.original = maps.Clone(values)
	m.relations = slices.Clone(relations)
}

// Changed reports scalar changes only. Unloaded fields are never implicitly dirty.
func (m Model) Changed(field string, value any) bool {
	old, ok := m.original[field]
	return ok && !reflect.DeepEqual(old, value)
}

// HasSnapshot reports whether the model originated from a successful load/create.
func (m Model) HasSnapshot() bool { return m.original != nil }

// ClonePtr detaches supported pointer scalars for generated snapshot/conversion code.
func ClonePtr[T any](v *T) *T {
	if v == nil {
		return nil
	}
	x := *v
	return &x
}

// Validator may be implemented by models for context-aware validation before writes.
// It observes the in-memory model, including unloaded fields on partial models.
// Use native Ent validators/hooks for rules requiring database mutation metadata.
type Validator interface{ Validate(context.Context) error }

// Validate invokes an optional model validator. Ent validates scalar mutations too.
func Validate(ctx context.Context, model any) error {
	if v, ok := model.(Validator); ok {
		return v.Validate(ctx)
	}
	return nil
}
